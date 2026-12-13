import assert from 'node:assert/strict';
import test from 'node:test';
import { DEFAULT_CA_CONFIG } from '../src/studio/catalog.ts';
import { loadCaConfig, saveCaConfig } from '../src/studio/storage.ts';

test('CA credentials migrate out of persistent storage and remain session-only', () => {
  const originalDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  const values = new Map();
  const fakeStorage = {
    getItem(key) { return values.has(key) ? values.get(key) : null; },
    setItem(key, value) { values.set(key, String(value)); },
    removeItem(key) { values.delete(key); },
  };
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: fakeStorage });
  try {
    fakeStorage.setItem('ps-studio:ca-config', JSON.stringify({
      ...DEFAULT_CA_CONFIG,
      enabled: true,
      certPath: '/tmp/proxy-ca.pem',
      proxyAuthUser: 'legacy-user',
      proxyAuthPass: 'legacy-secret',
    }));

    const loaded = loadCaConfig(DEFAULT_CA_CONFIG);
    assert.equal(loaded.enabled, true);
    assert.equal(loaded.certPath, '/tmp/proxy-ca.pem');
    assert.equal(loaded.proxyAuthUser, '');
    assert.equal(loaded.proxyAuthPass, '');

    const migrated = JSON.parse(fakeStorage.getItem('ps-studio:ca-config'));
    assert.equal('proxyAuthUser' in migrated, false);
    assert.equal('proxyAuthPass' in migrated, false);
    assert.equal(JSON.stringify(migrated).includes('legacy-secret'), false);

    saveCaConfig({ ...loaded, proxyAuthUser: 'session-user', proxyAuthPass: 'session-secret' });
    const persisted = fakeStorage.getItem('ps-studio:ca-config');
    assert.equal(persisted.includes('session-user'), false);
    assert.equal(persisted.includes('session-secret'), false);
    assert.equal(JSON.parse(persisted).enabled, true);
  } finally {
    if (originalDescriptor) Object.defineProperty(globalThis, 'localStorage', originalDescriptor);
    else delete globalThis.localStorage;
  }
});
