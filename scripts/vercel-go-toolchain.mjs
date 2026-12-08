// Resolução do toolchain Go usado pelo build da Vercel (scripts/vercel-build.mjs).
//
// Fonte única da versão: go.mod. Este módulo lê a versão de lá e nunca a
// duplica em outro lugar. O mapa PINNED_SHA256 abaixo guarda apenas os
// checksums oficiais dos arquivos dessa versão, como fallback de verificação
// quando a lista oficial de checksums (go.dev) não responde; ele precisa ser
// atualizado junto com o go.mod quando a versão do Go mudar (o teste
// TestGoModVersionHasPinnedChecksum, em cmd/web/vercelbuild, impõe isso).
//
// Ordem de resolução do executável `go`:
//   1. Go já instalado no ambiente, mas SOMENTE se for exatamente a versão
//      fixada no go.mod. Um Go de outra versão no builder seria uma fonte de
//      divergência silenciosa (e, com GOTOOLCHAIN=local, uma versão mais
//      antiga que a do go.mod quebraria o build); por isso ele é ignorado no
//      Linux. Fora do Linux (dev local no macOS/Windows, onde o download não
//      é suportado) ele ainda é aceito, com aviso, para não quebrar o dev.
//   2. Toolchain já baixado no cache de build da Vercel
//      (<root>/.vercel/cache/inovar-go-toolchain/<versão>), reutilizado entre
//      deploys sem nenhum download. A Vercel persiste o diretório
//      .vercel/cache entre builds bem-sucedidos (mesmo projeto/branch, até
//      um mês, limite de 5 GB em 2026); o cache é validado com `go version`
//      antes do reuso e descartado se estiver corrompido.
//   3. Download de go.dev (com retry e espelho dl.google.com), com o
//      checksum verificado contra a lista oficial — ou, se ela não responder,
//      contra o checksum fixado neste arquivo.
//
// Se o download falhar depois das tentativas, o erro é explícito e o build
// falha de forma limpa: o próximo deploy tenta de novo (a frio) ou reusa o
// cache, quando existir. Não há fallback silencioso para outra versão do Go.
import { createHash } from 'node:crypto';
import { execFileSync, spawnSync } from 'node:child_process';
import { access, chmod, mkdir, mkdtemp, readFile, rename, rm, writeFile } from 'node:fs/promises';
import { constants as fsConstants } from 'node:fs';
import os from 'node:os';
import path from 'node:path';

export const GO_RELEASES_URL = 'https://go.dev/dl/?mode=json&include=all';
export const GO_DOWNLOAD_BASE_URLS = ['https://go.dev/dl/', 'https://dl.google.com/go/'];
export const TOOLCHAIN_CACHE_DIRNAME = 'inovar-go-toolchain';

// Checksums SHA256 oficiais dos arquivos do Go fixado no go.mod, conferidos
// em https://go.dev/dl/?mode=json&include=all em 2026-12-08. Servem só como
// fallback de verificação quando a lista oficial não responde; o caminho
// normal continua consultando a lista oficial primeiro. Ao mudar a versão
// em go.mod, atualizar este mapa com os novos checksums oficiais.
export const PINNED_SHA256 = {
  'go1.26.0': {
    'go1.26.0.linux-amd64.tar.gz':
      'aac1b08a0fb0c4e0a7c1555beb7b59180b05dfc5a3d62e40e9de90cd42f88235',
    'go1.26.0.linux-arm64.tar.gz':
      'bd03b743eb6eb4193ea3c3fd3956546bf0e3ca5b7076c8226334afe6b75704cd',
  },
};

export function parseGoVersion(goModText) {
  const match = goModText.match(/^go\s+(\d+\.\d+\.\d+)/m);
  if (!match) throw new Error('A versão Go não foi encontrada no go.mod (esperado `go x.y.z`).');
  return match[1];
}

export function goArchFor(nodeArch) {
  if (nodeArch === 'arm64') return 'arm64';
  if (nodeArch === 'x64') return 'amd64';
  throw new Error(`Arquitetura Linux não suportada para Go: ${nodeArch}`);
}

export function archiveFilename(goVersion, arch) {
  return `${goVersion}.linux-${arch}.tar.gz`;
}

export function pinnedSha256(goVersion, filename) {
  return PINNED_SHA256[goVersion]?.[filename];
}

// Extrai `1.26.0` de `go version go1.26.0 linux/amd64`; null se irreconhecível.
export function parseGoVersionOutput(output) {
  const match = String(output ?? '').match(/go version go(\d+\.\d+\.\d+)/);
  return match ? match[1] : null;
}

function commandVersion(command) {
  const result = spawnSync(command, ['version'], { encoding: 'utf8', stdio: 'pipe', shell: false });
  if (result.error || result.status !== 0) return null;
  return parseGoVersionOutput(result.stdout);
}

function executableWorks(command) {
  return commandVersion(command) !== null;
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// Busca com retry e backoff. Retorna a Response quando `ok`; senão lança
// após esgotar as tentativas, com a causa da última tentativa na mensagem.
export async function fetchWithRetry(
  fetchImpl,
  url,
  { attempts = 3, delaysMs = [1000, 2000, 4000], sleepImpl = sleep } = {},
) {
  let lastError;
  for (let attempt = 0; attempt < attempts; attempt++) {
    try {
      const response = await fetchImpl(url);
      if (response.ok) return response;
      lastError = new Error(`HTTP ${response.status}`);
    } catch (error) {
      lastError = error;
    }
    if (attempt < attempts - 1) {
      await sleepImpl(delaysMs[Math.min(attempt, delaysMs.length - 1)]);
    }
  }
  throw new Error(
    `Falha ao buscar ${url} após ${attempts} tentativas: ${lastError?.message ?? lastError}`,
  );
}

// Resolve o SHA256 esperado do arquivo. Prefere a lista oficial do Go Team;
// se ela não responder (ou não listar a versão), usa o checksum fixado no
// repositório. Se a lista oficial listar um checksum diferente do fixado, o
// build falha: os artefatos de uma release do Go são imutáveis e a divergência
// indica mapa desatualizado ou resposta comprometida.
export async function resolveChecksum({ goVersion, filename, fetchImpl = fetch }) {
  let officialSha256;
  try {
    const response = await fetchWithRetry(fetchImpl, GO_RELEASES_URL, {
      attempts: 2,
      delaysMs: [1000, 3000],
    });
    const releases = await response.json();
    const release = releases.find((item) => item.version === goVersion);
    const archive = release?.files?.find(
      (item) => item.filename === filename && item.kind === 'archive',
    );
    officialSha256 = archive?.sha256;
  } catch (error) {
    console.warn(
      `Não foi possível consultar os checksums oficiais do Go (${error.message}); ` +
        'usando o checksum fixado no repositório.',
    );
  }
  const pinned = pinnedSha256(goVersion, filename);
  if (officialSha256 && pinned && officialSha256 !== pinned) {
    throw new Error(
      `O checksum oficial de ${filename} (${officialSha256}) difere do checksum fixado ` +
        'no repositório. Atualize PINNED_SHA256 em scripts/vercel-go-toolchain.mjs com o valor oficial.',
    );
  }
  const sha256 = officialSha256 ?? pinned;
  if (!sha256) {
    throw new Error(
      `A versão ${goVersion} ou seu checksum oficial não foi encontrado e não há ` +
        'checksum fixado para ela. Atualize PINNED_SHA256 em scripts/vercel-go-toolchain.mjs ' +
        'quando mudar a versão do Go no go.mod.',
    );
  }
  return { sha256, source: officialSha256 ? 'a lista oficial (go.dev)' : 'o checksum fixado no repositório' };
}

// Diretórios de cache do Go dentro do cache de build da Vercel, quando o
// build roda na Vercel (env VERCEL setada). Variáveis já definidas no
// ambiente são respeitadas (nunca sobrescritas). Fora da Vercel retorna {}
// (comportamento local inalterado).
export function goBuildCacheEnv(rootDir, env = process.env) {
  if (!env.VERCEL) return {};
  const cacheRoot = path.join(rootDir, '.vercel', 'cache');
  return {
    GOCACHE: env.GOCACHE || path.join(cacheRoot, 'gocache'),
    GOMODCACHE: env.GOMODCACHE || path.join(cacheRoot, 'gomodcache'),
    GOTMPDIR: env.GOTMPDIR || path.join(cacheRoot, 'gotmp'),
  };
}

// Limpa os caches do Go apontados por env (GOCACHE/GOMODCACHE/GOTMPDIR).
// Usa `go clean`, que sabe remover o module cache (diretórios e arquivos
// read-only 0555/0444) — um rm direto falha nessas permissões. O GOTMPDIR
// só guarda temporários e é removido com rm comum. Retorna false se a
// limpeza falhar; o chamador decide se retenta mesmo assim.
export async function clearGoBuildCache(go, env) {
  const result = spawnSync(go, ['clean', '-cache', '-modcache'], {
    env: { ...process.env, ...env },
    encoding: 'utf8',
    stdio: 'pipe',
    shell: false,
  });
  if (env.GOTMPDIR) {
    await rm(env.GOTMPDIR, { recursive: true, force: true });
  }
  return !result.error && result.status === 0;
}

// Escolhe onde guardar o toolchain: o cache de build da Vercel
// (<root>/.vercel/cache/...) quando o diretório pode ser criado e escrito,
// senão o diretório temporário do sistema (comportamento anterior). O cache
// da Vercel é restaurado antes do build e persistido após builds
// bem-sucedidos, então o toolchain sobrevive entre deploys.
export async function resolveToolchainDir(
  root,
  goVersion,
  { tmpdir = os.tmpdir(), probeDir = null } = {},
) {
  const cacheDir = path.join(root, '.vercel', 'cache', TOOLCHAIN_CACHE_DIRNAME, goVersion);
  const canUseCache =
    probeDir !== null
      ? await probeDir(cacheDir)
      : await (async () => {
          try {
            await mkdir(cacheDir, { recursive: true });
            await access(cacheDir, fsConstants.W_OK);
            return true;
          } catch {
            return false;
          }
        })();
  if (canUseCache) return { dir: cacheDir, location: 'cache de build da Vercel (.vercel/cache)' };
  return {
    dir: path.join(tmpdir, TOOLCHAIN_CACHE_DIRNAME, goVersion),
    location: 'diretório temporário (cache de build indisponível)',
  };
}

// O toolchain em cache só é reutilizado se o binário existir, executar e
// reportar exatamente a versão fixada. Qualquer divergência descarta o cache
// e força um novo download.
export async function cachedGoWorks(goBinary, version) {
  try {
    await chmod(goBinary, 0o755);
  } catch {
    return false;
  }
  return commandVersion(goBinary) === version;
}

// Baixa, verifica e extrai o toolchain para targetDir. Em caso de falha de
// rede, tenta go.dev e depois o espelho dl.google.com (mesma distribuição
// oficial), com retry em cada um, e falha com erro claro.
export async function downloadToolchain({
  filename,
  sha256,
  targetDir,
  fetchImpl = fetch,
  tmpdir = os.tmpdir(),
}) {
  let data;
  let lastError;
  for (const baseUrl of GO_DOWNLOAD_BASE_URLS) {
    const url = `${baseUrl}${filename}`;
    try {
      const response = await fetchWithRetry(fetchImpl, url, {
        attempts: 2,
        delaysMs: [1000, 3000],
      });
      data = Buffer.from(await response.arrayBuffer());
      break;
    } catch (error) {
      lastError = error;
    }
  }
  if (!data) {
    throw new Error(
      `Não foi possível baixar o Go (${filename}) de go.dev nem do espelho ` +
        `dl.google.com após as tentativas (${lastError?.message ?? lastError}). O deploy ` +
        'falhou antes de compilar; verifique a rede do builder e tente o deploy ' +
        'novamente — o toolchain em cache, quando existir, será reutilizado.',
    );
  }
  const checksum = createHash('sha256').update(data).digest('hex');
  if (checksum !== sha256) {
    throw new Error('O checksum do pacote Go não confere com o publicado pelo Go Team.');
  }

  const goBinary = path.join(targetDir, 'bin', 'go');
  const installRoot = await mkdtemp(path.join(tmpdir, 'inovar-go-install-'));
  const archivePath = path.join(installRoot, filename);
  try {
    await writeFile(archivePath, data, { mode: 0o600 });
    const parent = path.dirname(targetDir);
    const extractDir = path.join(parent, `${path.basename(targetDir)}-extract`);
    await rm(targetDir, { recursive: true, force: true });
    await rm(extractDir, { recursive: true, force: true });
    await mkdir(extractDir, { recursive: true });
    execFileSync('tar', ['-xzf', archivePath, '-C', extractDir]);
    await rename(path.join(extractDir, 'go'), targetDir);
    await chmod(goBinary, 0o755);
    const check = spawnSync(goBinary, ['version'], { encoding: 'utf8', shell: false });
    if (check.error || check.status !== 0) {
      const cause = check.error?.message || (check.stderr || '').trim() || `código ${check.status}`;
      throw new Error(`O Go foi baixado, mas não iniciou no builder: ${cause}`);
    }
    return goBinary;
  } finally {
    await rm(path.join(path.dirname(targetDir), `${path.basename(targetDir)}-extract`), {
      recursive: true,
      force: true,
    });
    await rm(installRoot, { recursive: true, force: true });
  }
}

export async function goExecutable(
  root,
  {
    fetchImpl = fetch,
    platform = process.platform,
    arch = process.arch,
    tmpdir = os.tmpdir(),
  } = {},
) {
  const goMod = await readFile(path.join(root, 'go.mod'), 'utf8');
  const version = parseGoVersion(goMod);
  const goVersion = `go${version}`;

  const systemVersion = commandVersion('go');
  if (systemVersion === version) {
    console.log(`Usando o Go ${goVersion} já instalado no ambiente.`);
    return 'go';
  }
  if (systemVersion) {
    if (platform !== 'linux') {
      console.warn(
        `O Go instalado (${systemVersion}) difere da versão fixada no go.mod (${goVersion}); ` +
          'o download automático só é suportado no Linux, então o build continua com o Go instalado.',
      );
      return 'go';
    }
    console.log(
      `O Go instalado (${systemVersion}) não é a versão fixada no go.mod (${goVersion}); ` +
        'usando o toolchain fixado.',
    );
  }

  if (platform !== 'linux') {
    throw new Error(
      'Go não está instalado neste ambiente e o download automático só é suportado no Linux.',
    );
  }
  const goArch = goArchFor(arch);
  const filename = archiveFilename(goVersion, goArch);
  const { dir: targetDir, location } = await resolveToolchainDir(root, goVersion, { tmpdir });
  const goBinary = path.join(targetDir, 'bin', 'go');
  if (await cachedGoWorks(goBinary, version)) {
    console.log(`Reutilizando o toolchain Go ${goVersion} do ${location} (${targetDir}).`);
    return goBinary;
  }

  console.log(`Baixando o Go ${goVersion} oficial para concluir a compilação.`);
  const { sha256, source } = await resolveChecksum({ goVersion, filename, fetchImpl });
  console.log(`Checksum SHA256 verificado contra ${source}.`);
  await downloadToolchain({ filename, sha256, targetDir, fetchImpl, tmpdir });
  console.log(`Toolchain Go ${goVersion} instalado em ${targetDir} (reutilizável no próximo build).`);
  return goBinary;
}
