import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {workflow,productionWorkflow,workflowInventory,inventory,scan,webProxy} from './policy.mjs';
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
test('accept the approved workflow inventory and reject extras', () => {
  assert.deepEqual(workflowInventory(['.github/workflows/ci.yml','README.md']), ['.github/workflows/ci.yml']);
  assert.deepEqual(workflowInventory([
    '.github/workflows/server-check.yml','.github/workflows/ci.yml',
    '.github/workflows/infra.yml','.github/workflows/deploy.yml',
  ]), ['.github/workflows/ci.yml','.github/workflows/deploy.yml','.github/workflows/infra.yml','.github/workflows/server-check.yml']);
  assert.throws(()=>workflowInventory(['.github/workflows/ci.yml','.github/workflows/deploy.yml']), /workflow inventory/);
  assert.throws(()=>workflowInventory(['.github/workflows/ci.yml','.github/workflows/extra.yml']), /workflow inventory/);
});
test('reject unpinned or over-privileged production workflows', () => {
  const pin = (name, sha) => `actions/${name}@${sha}`;
  const deploy = `on:
  workflow_run:
    workflows: ["CI"]
  workflow_dispatch:
permissions:
  contents: read
  actions: read
  statuses: read
jobs:
  deploy:
    permissions:
      contents: read
      statuses: write
    steps:
      - uses: ${pin('checkout','11d5960a326750d5838078e36cf38b85af677262')}
        with:
          persist-credentials: false
      - env:
          KEY: \${{ secrets.VPS_SSH_KEY }}
`;
  productionWorkflow('.github/workflows/deploy.yml', deploy);
  assert.throws(()=>productionWorkflow('.github/workflows/deploy.yml', deploy.replace(/checkout@[a-f0-9]{40}/,'checkout@v4')), /unapproved action/);
  productionWorkflow('.github/workflows/deploy.yml', deploy.replace('persist-credentials: false','ref: main\n          persist-credentials: false'));
  assert.throws(()=>productionWorkflow('.github/workflows/deploy.yml', deploy.replace('persist-credentials: false','persist-credentials: true')), /persist credentials/);
  assert.throws(()=>productionWorkflow('.github/workflows/deploy.yml', deploy.replace('statuses: write','statuses: write\n      contents: write')), /permissions/);
  assert.throws(()=>productionWorkflow('.github/workflows/deploy.yml', deploy.replace('VPS_SSH_KEY','OTHER_KEY')), /secret/);
  assert.throws(()=>productionWorkflow('.github/workflows/deploy.yml', deploy.replace('workflow_dispatch:','pull_request:')), /triggers/);
  const infra = `on:
  push:
    branches: [main]
  pull_request:
  workflow_dispatch:
permissions:
  contents: read
jobs:
  lint:
    steps:
      - uses: ${pin('checkout','11d5960a326750d5838078e36cf38b85af677262')}
        with:
          persist-credentials: false
      - uses: ${pin('upload-artifact','ea165f8d65b6e75b540449e92b4886f43607fa02')}
`;
  productionWorkflow('.github/workflows/infra.yml', infra);
  assert.throws(()=>productionWorkflow('.github/workflows/infra.yml', infra.replace('contents: read','contents: write')), /permissions/);
  assert.throws(()=>productionWorkflow('.github/workflows/infra.yml', infra+'\n          KEY: ${{ secrets.VPS_SSH_KEY }}\n'), /secrets/);
  const check = `on:
  workflow_dispatch:
permissions:
  contents: read
jobs:
  check:
    steps:
      - env:
          KEY: \${{ secrets.VPS_CHECK_SSH_KEY }}
`;
  productionWorkflow('.github/workflows/server-check.yml', check);
  assert.throws(()=>productionWorkflow('.github/workflows/server-check.yml', check.replace('VPS_CHECK_SSH_KEY','VPS_SSH_KEY')), /secret/);
  assert.throws(()=>productionWorkflow('.github/workflows/server-check.yml', check.replace('workflow_dispatch:','push:')), /workflow_dispatch/);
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
