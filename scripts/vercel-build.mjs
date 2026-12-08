// Build da Vercel: resolve o toolchain Go (scripts/vercel-go-toolchain.mjs)
// e compila o frontend Go/WASM com cmd/web/vercelbuild.
//
// A versão do Go vem do go.mod (fonte única). O toolchain é reutilizado do
// cache de build da Vercel (.vercel/cache) entre deploys; só é baixado de
// go.dev (com verificação de SHA256 e retry) quando não há Go instalado nem
// toolchain em cache.
//
// Na Vercel (env VERCEL setada), os caches do Go (GOCACHE, GOMODCACHE e
// GOTMPDIR) também vão para dentro de .vercel/cache, que a Vercel persiste
// entre builds bem-sucedidos do mesmo projeto/branch. Sem isso, cada deploy
// recompilava todos os pacotes a frio. Fora da Vercel nada muda: o build
// local continua usando os caches do usuário. Se um build falhar com o
// cache persistido (ex.: cache corrompido), os caches são limpos com
// `go clean` e o build é retentado uma única vez.
import { spawnSync } from 'node:child_process';
import { mkdir } from 'node:fs/promises';
import path from 'node:path';

import { clearGoBuildCache, goBuildCacheEnv, goExecutable } from './vercel-go-toolchain.mjs';

const root = process.cwd();

async function runGoBuild(go, extraEnv) {
  const result = spawnSync(go, ['run', '-buildvcs=false', './cmd/web/vercelbuild'], {
    cwd: root,
    stdio: 'inherit',
    env: { ...process.env, GOTOOLCHAIN: 'local', ...extraEnv },
    shell: false,
  });
  if (result.error) throw result.error;
  return result.status ?? 1;
}

const go = await goExecutable(root);
const cacheEnv = goBuildCacheEnv(root);
// O Go cria GOCACHE/GOMODCACHE sozinho, mas exige que GOTMPDIR já exista.
async function ensureCacheDirs(env) {
  for (const dir of Object.values(env)) {
    await mkdir(dir, { recursive: true });
  }
}
await ensureCacheDirs(cacheEnv);
let status = await runGoBuild(go, cacheEnv);
if (status !== 0 && Object.keys(cacheEnv).length > 0) {
  // O cache persistido pode ter corrompido (ex.: escrita parcial no deploy
  // anterior): limpar os caches do Go e retentar uma única vez a frio, em
  // vez de falhar o deploy de imediato.
  console.warn(
    'Build falhou com o cache Go persistido; limpando GOCACHE/GOMODCACHE/GOTMPDIR e retentando uma vez.',
  );
  await clearGoBuildCache(go, cacheEnv);
  await ensureCacheDirs(cacheEnv);
  status = await runGoBuild(go, cacheEnv);
}
if (status !== 0) process.exit(status);
