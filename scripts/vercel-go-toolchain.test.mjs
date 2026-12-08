// Testes do toolchain Go do build da Vercel (scripts/vercel-go-toolchain.mjs).
// Rode com: npm test   (node --test, sem dependências externas)
// Nada aqui toca na rede: o fetch é sempre um stub.
import assert from 'node:assert/strict';
import { access, chmod, mkdir, mkdtemp, readFile, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';

import {
  archiveFilename,
  cachedGoWorks,
  clearGoBuildCache,
  downloadToolchain,
  fetchWithRetry,
  goArchFor,
  goBuildCacheEnv,
  goExecutable,
  parseGoVersion,
  parseGoVersionOutput,
  pinnedSha256,
  resolveChecksum,
  resolveToolchainDir,
} from './vercel-go-toolchain.mjs';

const noSleep = async () => {};

function okResponse({ jsonValue = null, bytes = null } = {}) {
  return {
    ok: true,
    status: 200,
    json: async () => jsonValue,
    arrayBuffer: async () => Buffer.from(bytes ?? '').buffer.slice(0, (bytes ?? '').length),
  };
}

function failingFetch(error = new Error('rede indisponível')) {
  return async () => {
    throw error;
  };
}

function releasesJson(version, filename, sha256) {
  return [
    {
      version,
      files: [{ filename, kind: 'archive', sha256 }],
    },
  ];
}

async function tempRoot(t) {
  const root = await mkdtemp(path.join(os.tmpdir(), 'inovar-go-toolchain-test-'));
  t.after(async () => {
    await import('node:fs/promises').then((fs) => fs.rm(root, { recursive: true, force: true }));
  });
  return root;
}

async function writeGoMod(root, version = '1.26.0') {
  await writeFile(path.join(root, 'go.mod'), `module inovarapp\n\ngo ${version}\n`);
}

// SHA256 oficiais de go1.26.0 conferidos em go.dev em 2026-12-08. Se a versão
// do go.mod mudar, estes valores mudam junto com PINNED_SHA256.
const SHA_AMD64 = 'aac1b08a0fb0c4e0a7c1555beb7b59180b05dfc5a3d62e40e9de90cd42f88235';
const SHA_ARM64 = 'bd03b743eb6eb4193ea3c3fd3956546bf0e3ca5b7076c8226334afe6b75704cd';

test('parseGoVersion lê a versão do go.mod e rejeita go.mod sem versão', () => {
  assert.equal(parseGoVersion('module inovarapp\n\ngo 1.26.0\n'), '1.26.0');
  assert.equal(parseGoVersion('go 1.26.0\nrequire (\n)\n'), '1.26.0');
  assert.throws(() => parseGoVersion('module inovarapp\n'), /go\.mod/);
  assert.throws(() => parseGoVersion('go 1.26\n'), /go\.mod/);
});

test('goArchFor mapeia x64/arm64 e rejeita outras arquiteturas', () => {
  assert.equal(goArchFor('x64'), 'amd64');
  assert.equal(goArchFor('arm64'), 'arm64');
  assert.throws(() => goArchFor('ia32'), /não suportada/);
});

test('archiveFilename monta o nome do tarball oficial', () => {
  assert.equal(archiveFilename('go1.26.0', 'amd64'), 'go1.26.0.linux-amd64.tar.gz');
  assert.equal(archiveFilename('go1.26.0', 'arm64'), 'go1.26.0.linux-arm64.tar.gz');
});

test('pinnedSha256 guarda os checksums oficiais de go1.26.0', () => {
  assert.equal(pinnedSha256('go1.26.0', 'go1.26.0.linux-amd64.tar.gz'), SHA_AMD64);
  assert.equal(pinnedSha256('go1.26.0', 'go1.26.0.linux-arm64.tar.gz'), SHA_ARM64);
  assert.equal(pinnedSha256('go9.9.9', 'go9.9.9.linux-amd64.tar.gz'), undefined);
});

test('parseGoVersionOutput extrai a versão de `go version`', () => {
  assert.equal(parseGoVersionOutput('go version go1.26.0 linux/amd64'), '1.26.0');
  assert.equal(parseGoVersionOutput('go version go1.26.0 linux/arm64'), '1.26.0');
  assert.equal(parseGoVersionOutput('não é uma saída do go'), null);
  assert.equal(parseGoVersionOutput(''), null);
});

test('fetchWithRetry tenta de novo após falhas e desiste com erro claro', async () => {
  let calls = 0;
  const flaky = async () => {
    calls += 1;
    if (calls < 3) throw new Error('ECONNRESET');
    return okResponse();
  };
  const response = await fetchWithRetry(flaky, 'https://example.invalid/x', {
    attempts: 3,
    delaysMs: [0],
    sleepImpl: noSleep,
  });
  assert.equal(response.ok, true);
  assert.equal(calls, 3);

  calls = 0;
  await assert.rejects(
    fetchWithRetry(flaky, 'https://example.invalid/x', {
      attempts: 2,
      delaysMs: [0],
      sleepImpl: noSleep,
    }),
    /após 2 tentativas/,
  );

  let statusCalls = 0;
  const http500 = async () => {
    statusCalls += 1;
    return { ok: false, status: 500 };
  };
  await assert.rejects(
    fetchWithRetry(http500, 'https://example.invalid/x', {
      attempts: 2,
      delaysMs: [0],
      sleepImpl: noSleep,
    }),
    /HTTP 500/,
  );
  assert.equal(statusCalls, 2);
});

test('resolveChecksum prefere a lista oficial e usa o fixado quando ela falha', async () => {
  const official = async () =>
    okResponse({ jsonValue: releasesJson('go1.26.0', 'go1.26.0.linux-amd64.tar.gz', SHA_AMD64) });
  const fromOfficial = await resolveChecksum({
    goVersion: 'go1.26.0',
    filename: 'go1.26.0.linux-amd64.tar.gz',
    fetchImpl: official,
  });
  assert.equal(fromOfficial.sha256, SHA_AMD64);
  assert.match(fromOfficial.source, /oficial/);

  const fromPinned = await resolveChecksum({
    goVersion: 'go1.26.0',
    filename: 'go1.26.0.linux-amd64.tar.gz',
    fetchImpl: failingFetch(),
  });
  assert.equal(fromPinned.sha256, SHA_AMD64);
  assert.match(fromPinned.source, /fixado/);
});

test('resolveChecksum falha quando não há lista oficial nem checksum fixado', async () => {
  await assert.rejects(
    resolveChecksum({
      goVersion: 'go9.9.9',
      filename: 'go9.9.9.linux-amd64.tar.gz',
      fetchImpl: failingFetch(),
    }),
    /PINNED_SHA256/,
  );
});

test('resolveChecksum falha se o oficial divergir do fixado', async () => {
  const tampered = async () =>
    okResponse({
      jsonValue: releasesJson('go1.26.0', 'go1.26.0.linux-amd64.tar.gz', '0'.repeat(64)),
    });
  await assert.rejects(
    resolveChecksum({
      goVersion: 'go1.26.0',
      filename: 'go1.26.0.linux-amd64.tar.gz',
      fetchImpl: tampered,
    }),
    /difere do checksum fixado/,
  );
});

test('resolveToolchainDir prefere .vercel/cache e cai para tmp quando indisponível', async (t) => {
  const root = await tempRoot(t);
  const cached = await resolveToolchainDir(root, 'go1.26.0');
  assert.equal(
    cached.dir,
    path.join(root, '.vercel', 'cache', 'inovar-go-toolchain', 'go1.26.0'),
  );
  assert.match(cached.location, /cache de build/);

  const fallback = await resolveToolchainDir(root, 'go1.26.0', {
    probeDir: async () => false,
  });
  assert.equal(
    fallback.dir,
    path.join(os.tmpdir(), 'inovar-go-toolchain', 'go1.26.0'),
  );
  assert.match(fallback.location, /temporário/);
});

test('downloadToolchain falha com erro claro quando o download falha e não deixa resto', async (t) => {
  const root = await tempRoot(t);
  const targetDir = path.join(root, 'go1.26.0');
  const http500 = async () => ({ ok: false, status: 500 });
  await assert.rejects(
    downloadToolchain({
      filename: 'go1.26.0.linux-amd64.tar.gz',
      sha256: SHA_AMD64,
      targetDir,
      fetchImpl: http500,
      tmpdir: root,
    }),
    /Não foi possível baixar o Go.*dl\.google\.com/,
  );
  await assert.rejects(readFile(path.join(targetDir, 'bin', 'go')), /ENOENT/);
});

test('downloadToolchain rejeita tarball com checksum divergente', async (t) => {
  const root = await tempRoot(t);
  const wrongBytes = async () => okResponse({ bytes: 'conteúdo que não é o Go' });
  await assert.rejects(
    downloadToolchain({
      filename: 'go1.26.0.linux-amd64.tar.gz',
      sha256: SHA_AMD64,
      targetDir: path.join(root, 'go1.26.0'),
      fetchImpl: wrongBytes,
      tmpdir: root,
    }),
    /checksum do pacote Go não confere/,
  );
});

test('goExecutable reutiliza o toolchain em cache sem tocar na rede', async (t) => {
  const root = await tempRoot(t);
  await writeGoMod(root);
  const cacheDir = path.join(root, '.vercel', 'cache', 'inovar-go-toolchain', 'go1.26.0', 'bin');
  await mkdir(cacheDir, { recursive: true });
  const fakeGo = path.join(cacheDir, 'go');
  await writeFile(fakeGo, '#!/bin/sh\necho "go version go1.26.0 linux/amd64"\n');
  await chmod(fakeGo, 0o755);
  assert.equal(await cachedGoWorks(fakeGo, '1.26.0'), true);

  let fetchCalls = 0;
  const neverFetch = async () => {
    fetchCalls += 1;
    throw new Error('não deveria buscar na rede com cache válido');
  };
  const go = await goExecutable(root, { fetchImpl: neverFetch, tmpdir: root });
  assert.equal(go, fakeGo);
  assert.equal(fetchCalls, 0);
});

test('goExecutable falha com erro claro quando o download falha', async (t) => {
  const root = await tempRoot(t);
  await writeGoMod(root);
  await assert.rejects(
    goExecutable(root, { fetchImpl: failingFetch(), tmpdir: root }),
    /Não foi possível baixar o Go/,
  );
});

test('goExecutable usa o Go do sistema só quando a versão é exatamente a fixada', async (t) => {
  const root = await tempRoot(t);
  await writeGoMod(root);
  const binDir = path.join(root, 'bin');
  await mkdir(binDir, { recursive: true });
  const fakeGo = path.join(binDir, 'go');
  await writeFile(fakeGo, '#!/bin/sh\necho "go version go1.26.0 linux/amd64"\n');
  await chmod(fakeGo, 0o755);

  const originalPath = process.env.PATH;
  process.env.PATH = `${binDir}:${originalPath}`;
  t.after(() => {
    process.env.PATH = originalPath;
  });

  let fetchCalls = 0;
  const neverFetch = async () => {
    fetchCalls += 1;
    throw new Error('não deveria buscar na rede com Go do sistema');
  };
  assert.equal(await goExecutable(root, { fetchImpl: neverFetch, tmpdir: root }), 'go');
  assert.equal(fetchCalls, 0);

  // Com versão divergente no Linux, o Go do sistema é ignorado e o build
  // tenta o toolchain fixado — sem rede, falha com o erro de download.
  await writeFile(fakeGo, '#!/bin/sh\necho "go version go1.27.0 linux/amd64"\n');
  await assert.rejects(
    goExecutable(root, { fetchImpl: failingFetch(), tmpdir: root }),
    /Não foi possível baixar o Go/,
  );
});

test('goBuildCacheEnv retorna {} fora da Vercel e os caches em .vercel/cache na Vercel', () => {
  const root = '/repo';
  assert.deepEqual(goBuildCacheEnv(root, {}), {});
  assert.deepEqual(goBuildCacheEnv(root, { VERCEL: '1' }), {
    GOCACHE: path.join(root, '.vercel', 'cache', 'gocache'),
    GOMODCACHE: path.join(root, '.vercel', 'cache', 'gomodcache'),
    GOTMPDIR: path.join(root, '.vercel', 'cache', 'gotmp'),
  });
  // Variáveis já definidas no ambiente nunca são sobrescritas.
  assert.deepEqual(goBuildCacheEnv(root, { VERCEL: '1', GOCACHE: '/tmp/meu-gocache' }), {
    GOCACHE: '/tmp/meu-gocache',
    GOMODCACHE: path.join(root, '.vercel', 'cache', 'gomodcache'),
    GOTMPDIR: path.join(root, '.vercel', 'cache', 'gotmp'),
  });
});

test('clearGoBuildCache chama go clean -cache -modcache e remove o GOTMPDIR', async (t) => {
  const root = await tempRoot(t);
  const cacheEnv = {
    GOCACHE: path.join(root, 'gocache'),
    GOMODCACHE: path.join(root, 'gomodcache'),
    GOTMPDIR: path.join(root, 'gotmp'),
  };
  for (const dir of Object.values(cacheEnv)) await mkdir(dir, { recursive: true });
  await writeFile(path.join(cacheEnv.GOMODCACHE, 'readonly.txt'), 'x');
  await chmod(path.join(cacheEnv.GOMODCACHE, 'readonly.txt'), 0o444);
  const logFile = path.join(root, 'go-args.log');
  const fakeGo = path.join(root, 'go');
  // Emula `go clean`: registra os argumentos e apaga os caches (o Go real
  // sabe lidar com as permissões read-only do module cache).
  await writeFile(
    fakeGo,
    `#!/bin/sh\necho "$@" >> "${logFile}"\nchmod -R u+w "$GOCACHE" "$GOMODCACHE"\nrm -rf "$GOCACHE" "$GOMODCACHE"\n`,
  );
  await chmod(fakeGo, 0o755);
  assert.equal(await clearGoBuildCache(fakeGo, cacheEnv), true);
  assert.match(await readFile(logFile, 'utf8'), /clean -cache -modcache/);
  await assert.rejects(access(cacheEnv.GOTMPDIR));
});
