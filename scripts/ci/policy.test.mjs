import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {workflow,inventory,scan,webProxy} from './policy.mjs';
const read = p => readFileSync(p,'utf8');
const ci = read('.github/workflows/ci.yml');
test('accept checked-in workflow and reject drift', () => {
  workflow(ci);
  for (const change of [ci.replace(/checkout@[a-f0-9]{40}/,'checkout@v4'),
    ci.replace('contents: read','contents: write'),ci.replace('persist-credentials: false','persist-credentials: true'),
    ci.replace(/setup-go@[a-f0-9]{40}/,'setup-go@'+'a'.repeat(40))]) {
    assert.notEqual(change,ci);
    assert.throws(()=>workflow(change));
  }
});
test('refuse missing checksums, untrusted registries and manifest drift', () => {
  const pkg = JSON.parse(read('frontend/package.json'));
  const lock = JSON.parse(read('frontend/package-lock.json'));
  const mod = read('backend/go.mod'), sum = read('backend/go.sum');
  inventory(pkg,lock,mod,sum);
  assert.throws(()=>inventory(pkg,lock,mod,''),/Go checksum/);
  assert.throws(()=>inventory(pkg,lock,mod+'\nreplace example => ./tmp',sum),/replacements/);
  const entry = lock.packages['node_modules/next'];
  const valid = entry.resolved;
  entry.resolved = 'https://example.invalid/package.tgz';
  assert.throws(()=>inventory(pkg,lock,mod,sum),/integrity/);
  entry.resolved = valid;
  delete entry.integrity;
  assert.throws(()=>inventory(pkg,lock,mod,sum),/integrity/);
  delete pkg.dependencies.next;
  assert.throws(()=>inventory(pkg,lock,mod,sum),/lock mismatch/);
});
test('reject a synthetic credential without echoing it', () => {
  const fake = 'ghp_'+'a'.repeat(36);
  assert.throws(()=>scan('probe.txt', fake), e => e.message.includes('credential pattern') && !e.message.includes(fake));
  assert.throws(()=>scan('backend/.env',''),/private file/);
  scan('backend/.env.example','');
});

test('the compiled standalone server must use the Compose API', () => {
  const route = {source:'/api/:path*',destination:'http://api:8080/api/:path*'};
  assert.equal(webProxy({rewrites:{afterFiles:[route]}}),route.destination);
  for (const rewrites of [[],[route,route],[{...route,destination:'http://localhost:8080/api/:path*'}],
    [{...route,destination:'http://api:8080/:path*'}]]) {
    assert.throws(()=>webProxy({rewrites}),/compiled API/);
  }
});

test('refuse competing API rewrites across all Next routing phases', () => {
  const primary = {source:'/api/:path*',destination:'http://api:8080/api/:path*'};
  const specific = {source:'/api/v1/:rest*',destination:'http://localhost:8080/api/v1/:rest*'};
  const wildcard = {source:'/:all*',destination:'http://localhost:8080/:all*'};
  assert.equal(webProxy({rewrites:[primary]}),primary.destination);
  for (const rewrites of [
    {beforeFiles:[specific],afterFiles:[primary]},
    {afterFiles:[specific,primary]},
    {afterFiles:[primary],fallback:[wildcard]},
    [wildcard,primary], [primary,specific], [{...primary,has:[{type:'header',key:'x-fixture'}]}],
    {beforeFiles:[],afterFiles:[primary],fallback:[],unexpected:[specific]},
    {afterFiles:[primary],beforeFiles:null},
  ]) {
    assert.throws(()=>webProxy({rewrites}), /compiled API/);
  }
});
