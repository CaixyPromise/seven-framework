import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import ts from 'typescript';

const policySource = await readFile(
  new URL('../src/lib/navigation/runtimeFeaturePolicy.ts', import.meta.url),
  'utf8',
);
const appSource = await readFile(new URL('../src/App.tsx', import.meta.url), 'utf8');
const { outputText, diagnostics = [] } = ts.transpileModule(policySource, {
  compilerOptions: {
    module: ts.ModuleKind.ESNext,
    target: ts.ScriptTarget.ES2022,
  },
  reportDiagnostics: true,
});
assert.deepEqual(diagnostics, []);

const policy = await import(`data:text/javascript;base64,${Buffer.from(outputText).toString('base64')}`);
const {
  SAFE_RUNTIME_FEATURES,
  buildRuntimeRouteManifest,
  filterRoutesByRuntimeFeatures,
  findRuntimeRouteFeature,
  isRuntimeFeatureEnabled,
  normalizeRuntimeFeatures,
} = policy;

test('App waits for runtime features before creating its only router', () => {
  assert.doesNotMatch(appSource, /createPublicRuntimeRouter/);
  assert.match(appSource, /features\s*\?\s*createRuntimeRouter\(features\)\s*:\s*null/);
  assert.match(appSource, /if\s*\(!router\)/);
});

test('uses features.enabled as the authoritative capability source', () => {
  const normalized = normalizeRuntimeFeatures({
    features: { enabled: ['platform.control', 'federation.hub', 'platform.control'] },
    platform: {
      mode: 'hub',
      capabilities: {
        controlPlane: false,
        federatedHubLogin: false,
        nodeApi: true,
      },
    },
    docker: { enabled: true },
  });

  assert.deepEqual(normalized.features.enabled, ['platform.control', 'federation.hub']);
  assert.equal(isRuntimeFeatureEnabled(normalized, 'platform.control'), true);
  assert.equal(isRuntimeFeatureEnabled(normalized, 'federation.node'), false);
  assert.equal(normalized.docker.enabled, false);
});

test('converts the legacy capability contract only when features.enabled is absent', () => {
  const normalized = normalizeRuntimeFeatures({
    platform: {
      mode: 'node',
      capabilities: {
        controlPlane: true,
        federatedHubLogin: true,
        nodeApi: true,
      },
    },
    docker: { enabled: true },
  });

  assert.deepEqual(normalized.features.enabled, [
    'platform.control',
    'federation.hub',
    'federation.node',
    'docker.admin',
  ]);
});

test('rejects malformed features.enabled instead of trusting legacy fields', () => {
  assert.throws(() => normalizeRuntimeFeatures({
    features: { enabled: 'platform.control' },
    platform: {
      mode: 'hub',
      capabilities: {
        controlPlane: true,
        federatedHubLogin: true,
        nodeApi: true,
      },
    },
    docker: { enabled: true },
  }), /运行特性接口返回异常/);
});

test('declares optional route capabilities independently of platform mode', () => {
  assert.equal(findRuntimeRouteFeature('/system/platform')?.featureCode, 'platform.control');
  assert.equal(findRuntimeRouteFeature('/system/hub-node/abc')?.featureCode, 'federation.hub');
  assert.equal(findRuntimeRouteFeature('/system/docker/images')?.featureCode, 'docker.admin');
  assert.equal(findRuntimeRouteFeature('/system/external-login-provider')?.featureCode, 'external.login');
});

test('filters disabled auto routes before router creation and preserves core routes', () => {
  const routes = [{
    children: [{
      path: 'system',
      children: [
        { path: 'platform', element: 'platform' },
        { path: 'hub-node', element: 'hub' },
        { path: 'docker', element: 'docker' },
        { path: 'external-login-provider', element: 'external-login' },
        { path: 'user', element: 'user' },
      ],
    }],
  }];
  const features = normalizeRuntimeFeatures({
    features: { enabled: ['federation.hub'] },
  });

  const filtered = buildRuntimeRouteManifest(features, routes);
  const systemChildren = filtered[0].children[0].children;
  assert.deepEqual(systemChildren.map((route) => route.path), [
    'hub-node',
    'user',
  ]);
});

test('fails closed for feature-coded menu routes while leaving core routes available', () => {
  const routes = [
    { path: '/custom-node', name: 'Node', featureCode: 'federation.node' },
    { path: '/system/platform', name: 'Platform' },
    {
      path: '/system/external-login-provider',
      name: 'External login',
      featureCode: 'platform.control',
    },
    { path: '/system/user', name: 'User' },
  ];

  assert.deepEqual(
    filterRoutesByRuntimeFeatures(routes, SAFE_RUNTIME_FEATURES).map((route) => route.path),
    ['/system/user'],
  );
});

test('account bindings require an explicitly enabled external login module', async () => {
  const code = policy.RUNTIME_FEATURE_CODES.EXTERNAL_LOGIN;
  assert.equal(code, 'external.login');
  assert.equal(isRuntimeFeatureEnabled(undefined, code), false);
  assert.equal(isRuntimeFeatureEnabled(SAFE_RUNTIME_FEATURES, code), false);
  for (const enabled of [[], ['federation.hub'], ['external.login']]) {
    const features = normalizeRuntimeFeatures({ features: { enabled } });
    assert.equal(isRuntimeFeatureEnabled(features, code), enabled.includes(code));
  }
  const card = await readFile(
    new URL('../src/app/account/settings/components/ExternalBindingsCard.tsx', import.meta.url),
    'utf8',
  );
  assert.match(card, /isRuntimeFeatureEnabled\(features.data, RUNTIME_FEATURE_CODES.EXTERNAL_LOGIN\)/);
  assert.match(card, /queryFn: listCurrentExternalBindings,\s+enabled,/);
  assert.doesNotMatch(card, /40400/);
});

test('menus, direct URLs and shortcuts respect independent module switches', () => {
  const entries = [
    ['/system/files', 'file'],
    ['/system/file-tasks', 'file'],
    ['/system/storage', 'file'],
    ['/system/observability', 'observability'],
    ['/system/external-login-provider', 'external.login'],
    ['/oauth/landing/github', 'external.login'],
  ];
  for (const [path, code] of entries) {
    const routes = [{ path, element: 'optional' }];
    for (const enabled of [[], ['platform.control'], [code]]) {
      const features = normalizeRuntimeFeatures({ features: { enabled } });
      const allowed = enabled.includes(code);
      assert.equal(policy.isPathAllowedByRuntimeFeatures(path + '?tab=1', features), allowed);
      assert.equal(buildRuntimeRouteManifest(features, routes).length, Number(allowed));
      assert.equal(filterRoutesByRuntimeFeatures(routes, features).length, Number(allowed));
    }
  }
  for (const path of ['/system/runtime-log', '/system/operation-log', '/system/config', '/login']) {
    assert.equal(policy.isPathAllowedByRuntimeFeatures(path, SAFE_RUNTIME_FEATURES), true);
  }
});

test('cache governance alone does not allow manual refresh', async () => {
  const code = policy.RUNTIME_FEATURE_CODES.CACHE_GLOBAL_REFRESH;
  assert.equal(code, 'cache.global-refresh');
  for (const enabled of [[], ['cache.governance'], ['cache.governance', code]]) {
    const features = normalizeRuntimeFeatures({ features: { enabled } });
    assert.equal(isRuntimeFeatureEnabled(features, code), enabled.includes(code));
  }
  const page = await readFile(new URL('../src/app/system/config/page.tsx', import.meta.url), 'utf8');
  assert.match(page, /useRuntimeFeature\('CACHE_GLOBAL_REFRESH'\)/);
});

test('only the five legacy Docker tabs inherit workbench access', () => {
  for (const tab of ['containers', 'images', 'compose', 'operations', 'registries']) {
    assert.equal(policy.legacyDockerMenuPath('/system/docker/' + tab), '/system/docker');
  }
  for (const path of ['/system/docker/unknown', '/system/docker/images/new', '/system/files']) {
    assert.equal(policy.legacyDockerMenuPath(path), undefined);
  }
});

test('external callbacks accept configured and managed providers independently of branding', async () => {
  const { isExternalProviderCode } = await import('../src/lib/auth/routes.ts');
  for (const code of ['github', 'google', 'oidc', 'company-login', 'hub:node_01.test']) {
    assert.equal(isExternalProviderCode(code), true, code);
  }
  for (const code of ['', 'hub:', '../oauth', 'oidc/other', 'a'.repeat(64), 'hub:' + 'x'.repeat(61)]) {
    assert.equal(isExternalProviderCode(code), false, code);
  }
});

test('connected nodes offer their own provider once and require HTTPS outside development', async () => {
  const hub = await import('../src/app/system/hub-node/controllerContract.ts');
  const policy = { loginMethods: [{ providerCode: 'google' }] };
  assert.deepEqual(hub.deriveExistingProviderOptions(policy).map(x => x.value), ['google']);
  const options = () => hub.deriveExistingProviderOptions(policy, 'qa-node').map(x => x.value);
  assert.deepEqual(options(), ['google', 'hub:qa-node']);
  policy.loginMethods.push({ providerCode: 'hub:qa-node' });
  assert.deepEqual(options(), ['google', 'hub:qa-node']);
  for (const valid of [hub.isValidHubIssuer, hub.isValidFederationRedirectUri]) {
    assert.equal(valid('http://127.0.0.1:39101/path'), false);
    assert.equal(valid('https://user@hub.example/path'), false);
    assert.equal(valid('https://hub.example/path'), true);
  }
});
