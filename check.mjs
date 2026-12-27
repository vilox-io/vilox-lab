#!/usr/bin/env node
// Local acceptance of Lab author sources. No Engine, device, or backend is used.
import assert from 'node:assert/strict';
import { mkdtemp, readFile, writeFile, rm, access } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { execFileSync, spawnSync } from 'node:child_process';

const lab = dirname(fileURLToPath(import.meta.url));
if (process.argv.length !== 3 && !(process.argv.length === 5 && process.argv[3] === '--example')) {
  console.error('Usage: node check.mjs /absolute/path/to/vilox-runtime [--example unpacked-workspace]');
  process.exit(2);
}
const worker = join(resolve(process.argv[2]), 'worker');
const requireWorker = createRequire(join(worker, 'package.json'));
const example = process.argv.length === 5 ? resolve(process.argv[4]) : undefined;
const exampleCase = 'cases/first-run.vilox.ts';
// Enumerate the same tracked case files as packaging/acceptance.py collect,
// rooted at the Lab checkout so testIds match the acceptance inventory.
const gitEntries = (options) => execFileSync('git', ['-C', lab, 'ls-files', '-z', ...options, '--', 'tests/*.vilox.ts'], { encoding: 'utf8' })
  .split('\u0000').filter(Boolean).sort();
const untracked = gitEntries(['--others']);
if (untracked.length) {
  throw new Error('LAB_UNTRACKED_CASES: ' + untracked.join(', '));
}
const entries = gitEntries([]);
if (!entries.length) {
  throw new Error('LAB_CASES_EMPTY');
}
const preparation = {
  hostOrigin: 'http://lab-host.invalid',
  serverInstance: 'local-collection-instance',
  devices: {
    'device-a': { routeId: 'fixture-route-a', deviceOrigin: 'http://lab-device-a.invalid',
      hostOrigin: 'http://lab-host.invalid', transport: 'h2c', kind: 'reverse', proofRef: 'fixture-only:a' },
    'device-b': { routeId: 'fixture-route-b', deviceOrigin: 'https://lab-device-b.invalid',
      hostOrigin: 'https://lab-lan.invalid', transport: 'tls', kind: 'direct', proofRef: 'fixture-only:b' },
  },
};
const workspace = {
  apps: { android: 'dev.vilox.lab', ios: 'dev.vilox.lab', harmony: 'dev.vilox.lab' },
  allowedApps: {},
  backendOrigins: [preparation.hostOrigin],
};

function typecheck() {
  const ts = requireWorker('typescript');
  const rootNames = [
    ...entries, 'tests/lab.ts', 'tests/vilox.config.ts', 'tests/author-api.typecheck.ts',
    'vilox.config.ts', 'example/vilox.config.ts', 'example/first-run.ts',
  ].map(name => join(lab, name));
  if (example) rootNames.push(join(example, 'vilox.config.ts'), join(example, exampleCase));
  const program = ts.createProgram({
    rootNames,
    options: {
      strict: true, noEmit: true,
      target: ts.ScriptTarget.ES2023,
      module: ts.ModuleKind.ESNext,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
      baseUrl: lab,
      paths: { '@vilox/test': [join(worker, 'dist', 'index.d.ts')] },
      types: ['node'], typeRoots: [join(lab, 'tests', 'node_modules', '@types')],
      esModuleInterop: true,
    },
  });
  const diagnostics = ts.getPreEmitDiagnostics(program);
  if (diagnostics.length) {
    process.stderr.write(ts.formatDiagnosticsWithColorAndContext(diagnostics, {
      getCanonicalFileName: name => name,
      getCurrentDirectory: () => lab,
      getNewLine: () => '\n',
    }));
    throw new Error('LAB_TYPECHECK_FAILED');
  }
}

async function collectSnapshot(directory, request) {
  const input = join(directory, 'collect-input.json');
  const output = join(directory, 'snapshot.json');
  await writeFile(input, JSON.stringify(request));
  // Do not inherit any Engine socket/token or preload options from the host.
  const env = Object.fromEntries(['PATH', 'HOME', 'TMPDIR', 'LANG', 'GOMAXPROCS'].filter(key => process.env[key] !== undefined)
    .map(key => [key, process.env[key]]));
  const runner = join(worker, 'dist', 'runner.js');
  const result = spawnSync(process.execPath, [runner, 'collect', input, output], {
    cwd: request.root, env, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024,
  });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    process.stderr.write(result.stdout ?? '');
    process.stderr.write(result.stderr ?? '');
    // The production CLI may intentionally redact its exception to WORKER_FAILED.
    // Re-run that same exported collector in an equally isolated child only to
    // report the original validation error. A diagnostic success never overrides
    // the failed CLI result, and no registration/production check is bypassed.
    const diagnostic = spawnSync(process.execPath, ['--input-type=module', '--eval', `
      const { collect } = await import(${JSON.stringify(pathToFileURL(runner).href)});
      try { await collect(${JSON.stringify(input)}, ${JSON.stringify(join(directory, 'diagnostic-snapshot.json'))}); }
      catch (error) { console.error(error?.stack ?? error); process.exitCode = 1; }
    `], { cwd: request.root, env, encoding: 'utf8', maxBuffer: 16 * 1024 * 1024 });
    if (diagnostic.error) process.stderr.write(String(diagnostic.error) + '\n');
    process.stderr.write(diagnostic.stdout ?? '');
    process.stderr.write(diagnostic.stderr ?? '');
    throw new Error('LAB_REAL_COLLECTION_FAILED: exit ' + result.status);
  }
  return JSON.parse(await readFile(output, 'utf8'));
}

async function collect(directory) {
  const snapshot = await collectSnapshot(directory, {
    root: lab, entryPoints: entries,
    config: { labPreparation: preparation, workspaceSnapshot: workspace },
  });
  assert.ok(snapshot.manifest.length > 0, 'the Lab author entries must register cases');
  assert.deepEqual(snapshot.config.labPreparation, preparation, 'preparation must survive the actual frozen snapshot');
  assert.deepEqual(snapshot.config.workspaceSnapshot, workspace, 'host backend scope must survive the snapshot');
  assert.equal(new Set(snapshot.manifest.map(test => test.testId)).size, snapshot.manifest.length,
    'each collected Lab case must have a unique test ID');
  for (const test of snapshot.manifest) {
    // Acceptance cases that extend runtimeKinds to physical must declare the
    // full platform set explicitly; a subset declaration is still an exclusion.
    if (test.options.platforms !== undefined) {
      assert.deepEqual([...test.options.platforms].sort(), ['android', 'harmony', 'ios'],
        'Lab cases may not silently exclude a platform: ' + test.title);
    }
  }
  return snapshot;
}

async function preparationChecks(directory) {
  const sdk = await import(pathToFileURL(join(worker, 'dist', 'index.js')).href);
  const { build } = requireWorker('esbuild');
  const helper = join(directory, 'lab-helper.mjs');
  await build({
    entryPoints: [join(lab, 'tests', 'lab.ts')], outfile: helper,
    platform: 'node', format: 'esm', bundle: true,
    plugins: [{ name: 'one-worker-sdk', setup(builder) {
      builder.onResolve({ filter: /^@vilox\/test$/ }, () => ({ path: join(worker, 'dist', 'index.js'), external: true }));
    } }],
  });
  const { launchArguments, open, backendState } = await import(pathToFileURL(helper).href);
  function fixture(platform) {
    const deadline = Date.now() + 60_000;
    sdk.installRuntime({
      mode: 'attempt', root: directory, tests: [], assets: {}, currentFile: '', deviceId: 'device-a',
      platform, deadline, signal: new AbortController().signal, fenced: false, frozen: true,
    });
    const events = [];
    const backendCalls = [];
    return {
      events,
      backendCalls,
      timeouts: Object.freeze({
        assertionMs: 5000,
        remainingMs: () => {
          const remaining = Math.floor(deadline - Date.now());
          if (remaining < 1) throw new Error('TEST_TIMEOUT');
          return remaining;
        },
      }),
      ui: {
        observe: async () => { assert.fail('Lab preparation must not call ui.observe to discover device identity'); },
        locator: () => ({
          click: async () => {},
          scrollIntoViewIfNeeded: async () => {},
          waitFor: async () => {},
        }),
      },
      backend: { get: async (path, options) => {
        backendCalls.push({ path, options });
        assert.equal(options, undefined, 'Lab backend requests must rely on the workspace-unique registered origin, never a caller-specified one');
        if (path.startsWith('/qa/state?run=')) return { counts: {}, requests: [], logins: 0, orders: [], wsMessages: 0, sseStreams: 0, grpcCalls: 0 };
        assert.equal(path, '/qa/preparation');
        return { instance: 'lab-instance', deviceOrigin: 'https://lab.vilox.test:9443',
          webOrigin: 'http://lab.vilox.test:8787', untrustedTlsOrigin: 'https://lab.vilox.test:9444' };
      } },
      app: {
        terminate: async () => { events.push({ type: 'terminate' }); },
        launch: async options => { events.push({ type: 'launch', options }); },
      },
    };
  }
  const checks = [];
  const androidArguments = {
    labServer: 'https://lab.vilox.test:9443', labServerInstance: 'lab-instance', labRenderDelay: 'off',
    labRun: 'local-run', labStartup: 'off',
  };
  const crossOriginArguments = { ...androidArguments, labWebServer: 'http://lab.vilox.test:8787' };
  for (const platform of ['android', 'ios', 'harmony']) {
    const context = fixture(platform);
    const args = await launchArguments(context, 'local-run');
    assert.deepEqual(context.backendCalls, [{
      path: '/qa/preparation', options: undefined,
    }]);
    assert.deepEqual(args, androidArguments);
    assert.equal('labProxy' in args, false);
    assert.equal('labFixtureTLS' in args, false);
    checks.push(platform + ' launch arguments carry only the shared Lab endpoint');

    const crossOriginContext = fixture(platform);
    const crossOriginArgs = await launchArguments(crossOriginContext, 'cross-origin-run', 'off', true);
    assert.deepEqual(crossOriginArgs, { ...crossOriginArguments, labRun: 'cross-origin-run' });
    checks.push(platform + ' enables the HTTP parent only for explicit cross-origin cases');
  }
  const stateContext = fixture('android');
  await backendState(stateContext, 'state-run');
  assert.deepEqual(stateContext.backendCalls, [{
    path: '/qa/state?run=state-run', options: undefined,
  }]);
  checks.push('backendState relies on the workspace-unique registered origin');
  const context = fixture('android');
  const run = await open(context, 'home', { renderDelay: 'off' });
  assert.deepEqual(context.events, [
    { type: 'terminate' },
    { type: 'launch', options: { arguments: { ...androidArguments, labRun: run } } },
  ]);
  assert.deepEqual(context.backendCalls, [{
    path: '/qa/preparation', options: undefined,
  }]);
  checks.push('open terminates then launches with the new preparation arguments');

  const crossOriginContext = fixture('android');
  const crossOriginRun = await open(crossOriginContext, 'hybrid', { renderDelay: 'off', crossOrigin: true });
  assert.deepEqual(crossOriginContext.events, [
    { type: 'terminate' },
    { type: 'launch', options: { arguments: { ...crossOriginArguments, labRun: crossOriginRun } } },
  ]);
  checks.push('open forwards the explicit cross-origin setting to app launch');
  return checks;
}

let directory;
try {
  assert.ok(Number(process.versions.node.split('.')[0]) >= 24, 'use the product Node 24 runtime');
  await access(join(worker, 'dist', 'runner.js'));
  await access(join(worker, 'dist', 'index.d.ts'));
  if (example) {
    const manifest = JSON.parse(await readFile(join(example, 'example.json'), 'utf8'));
    assert.equal(manifest.case, exampleCase, 'unexpected offline example case path');
  }
  typecheck();
  directory = await mkdtemp(join(tmpdir(), 'vilox-lab-check-'));
  const snapshot = await collect(directory);
  let firstRun;
  if (example) {
    const exampleDirectory = await mkdtemp(join(directory, 'example-'));
    const offline = await collectSnapshot(exampleDirectory, { root: example, entryPoints: [exampleCase] });
    assert.deepEqual(offline.manifest.map(test => test.file), [exampleCase]);
    firstRun = { file: exampleCase, testId: offline.manifest[0].testId };
  }
  const checks = await preparationChecks(directory);
  console.log(JSON.stringify({
    typecheck: 'passed', realCollection: 'passed', preparationChecks: checks, firstRun,
    testCount: snapshot.manifest.length,
    tests: snapshot.manifest.map(test => ({
      testId: test.testId, title: test.title, file: test.file,
    })),
  }, null, 2));
} catch (error) {
  console.error(error);
  process.exitCode = 1;
} finally {
  if (directory) await rm(directory, { recursive: true, force: true });
}
