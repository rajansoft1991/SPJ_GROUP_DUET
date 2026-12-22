// F30. Run from the repository root. No dependency installation is needed.
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

const pins = new Map(Object.entries({
  "checkout": "11d5960a326750d5838078e36cf38b85af677262",
  "setup-go": "40f1582b2485089dde7abd97c1529aa768e1baff",
  "setup-node": "49933ea5288caeca8642d1e84afbd3f7d6820020",
  "download-artifact": "d3f86a106a0bac45b974a628896c90dbdf5c8093",
  "upload-artifact": "ea165f8d65b6e75b540449e92b4886f43607fa02"
}));
const fail = message => { throw new Error(message); };
const git = (...args) => execFileSync('git', args, {encoding: 'utf8'}).trimEnd();
export const sha = bytes => createHash('sha256').update(bytes).digest('hex');

const ciWorkflow = '.github/workflows/ci.yml';
const productionWorkflows = [
  '.github/workflows/deploy.yml',
  '.github/workflows/infra.yml',
  '.github/workflows/server-check.yml',
];
const approvedInventories = [
  [ciWorkflow],
  [ciWorkflow, ...productionWorkflows],
];

function checkoutDiscardsCredentials(lines, n, anywhere) {
  if (lines[n+1]?.trim() !== 'with:') return false;
  if (!anywhere) return lines[n+2]?.trim() === 'persist-credentials: false';
  const indent = lines[n].match(/^\s*/)[0].length;
  let discarded = false;
  for (let i = n + 2; i < lines.length; i++) {
    if (!lines[i].trim()) continue;
    if (lines[i].match(/^\s*/)[0].length <= indent) break;
    if (lines[i].trim() === 'persist-credentials: true') return false;
    if (lines[i].trim() === 'persist-credentials: false') discarded = true;
  }
  return discarded;
}

function pinnedActions(body, {requireFullInventory, persistAnywhere = false}) {
  const actions = [];
  const lines = body.split('\n');
  for (const [n,line] of lines.entries()) {
    if (!/\buses\s*:/.test(line)) continue;
    const m = line.match(/^ +(?:- )?uses: actions\/([\w-]+)@([0-9a-f]{40})(?: +#.*)?$/);
    if (!m || pins.get(m[1]) !== m[2]) fail('unapproved action on line '+(n+1));
    if (m[1] === 'checkout' && !checkoutDiscardsCredentials(lines, n, persistAnywhere))
      fail('checkout may not persist credentials');
    actions.push(m[1]);
  }
  if (requireFullInventory && new Set(actions).size !== pins.size) fail('unexpected action inventory');
  return actions;
}

function secretNames(body) {
  return [...body.matchAll(/\bsecrets\s*[.[]\s*([A-Z0-9_]+)/g)].map(m => m[1]);
}

function permissionBlocks(body) {
  const lines = body.split('\n');
  const blocks = [];
  for (let i = 0; i < lines.length; i++) {
    if (!/^\s*permissions:\s*$/.test(lines[i])) continue;
    const indent = lines[i].match(/^\s*/)[0].length;
    const entries = [];
    for (let j = i + 1; j < lines.length; j++) {
      if (!lines[j].trim()) break;
      const m = lines[j].match(/^(\s*)([\w-]+):\s*(\S+)\s*$/);
      if (!m || m[1].length <= indent) break;
      entries.push(m[2]+':'+m[3]);
    }
    blocks.push(entries.sort().join(','));
  }
  return blocks;
}

function triggerBlock(body) {
  const m = body.match(/^on:\n([\s\S]*?)\n(?:permissions:|concurrency:)/m);
  if (!m) fail('workflow triggers are missing');
  return m[1];
}

export function workflow(source) {
  const body = source.replace(/\r\n/g, '\n');
  if (!/^permissions:\n  contents: read\n\n/m.test(body) ||
      (body.match(/^\s*permissions:/gm) || []).length !== 1 ||
      /\bpull_request_target\b|\bwrite-all\b|\bsecrets\s*[.[]/.test(body))
    fail('workflow must have a read-only token and no secret inputs');
  pinnedActions(body, {requireFullInventory: true});
  return Object.fromEntries(pins);
}

// Approved production workflows may appear only together with CI. Each file keeps
// its own trigger, permission and secret allowlist. Actions stay pinned.
export function productionWorkflow(path, source) {
  const body = source.replace(/\r\n/g, '\n');
  if (/\bpull_request_target\b|\bwrite-all\b/.test(body)) fail('unauthorized workflow trigger or permission');
  const secrets = secretNames(body);
  const blocks = permissionBlocks(body);
  const triggers = triggerBlock(body);
  const actions = pinnedActions(body, {requireFullInventory: false, persistAnywhere: true});
  if (path === '.github/workflows/deploy.yml') {
    if (!/^\s*workflow_run:\s*$/m.test(triggers) || !/^\s*workflow_dispatch:\s*$/m.test(triggers) ||
        /^\s*pull_request/m.test(triggers) || /^\s*push:/m.test(triggers))
      fail('deploy triggers must stay workflow_run and workflow_dispatch');
    if (blocks.join('|') !== 'actions:read,contents:read,statuses:read|contents:read,statuses:write')
      fail('deploy permissions exceed the approved set');
    const allowed = new Set(['VPS_SSH_KEY','VPS_KNOWN_HOSTS','VPS_HOST','VPS_PORT','VPS_USER']);
    if (!secrets.length || secrets.some(name => !allowed.has(name))) fail('deploy secret is not approved');
    if (actions.some(name => name !== 'checkout')) fail('unexpected action inventory');
    return;
  }
  if (path === '.github/workflows/infra.yml') {
    if (!/^\s*push:\s*$/m.test(triggers) || !/^\s*pull_request:\s*$/m.test(triggers) ||
        !/^\s*workflow_dispatch:\s*$/m.test(triggers) || /^\s*workflow_run:/m.test(triggers))
      fail('infra triggers must stay push, pull_request and workflow_dispatch');
    if (blocks.join('|') !== 'contents:read') fail('infra permissions exceed the approved set');
    if (secrets.length) fail('infra workflow must not use secrets');
    if (actions.some(name => name !== 'checkout' && name !== 'upload-artifact')) fail('unexpected action inventory');
    return;
  }
  if (path === '.github/workflows/server-check.yml') {
    if (!/^\s*workflow_dispatch:\s*$/m.test(triggers) || /^\s*(?:push|pull_request|workflow_run):/m.test(triggers))
      fail('server check may run only by workflow_dispatch');
    if (blocks.join('|') !== 'contents:read') fail('server check permissions exceed the approved set');
    const allowed = new Set(['VPS_CHECK_SSH_KEY','VPS_KNOWN_HOSTS','VPS_HOST','VPS_PORT','VPS_USER']);
    if (!secrets.length || secrets.some(name => !allowed.has(name))) fail('server check secret is not approved');
    if (actions.length) fail('unexpected action inventory');
    return;
  }
  fail('review workflow inventory');
}

export function workflowInventory(paths) {
  const workflows = [...paths].filter(p => /^\.github\/workflows\/.*\.ya?ml$/.test(p)).sort();
  const key = workflows.join('\n');
  if (!approvedInventories.some(list => list.join('\n') === key)) fail('review workflow inventory');
  return workflows;
}

// Check the proxy baked into the standalone Next server, including its route path.
export function webProxy(manifest) {
  const rules = manifest?.rewrites;
  // The app declares one unconditional proxy. An extra rule, including a wildcard
  // in another phase, can take precedence. Review any future routing change here.
  const phases = ['beforeFiles','afterFiles','fallback'];
  const invalid = () => fail('compiled API rewrite differs from the Compose target');
  if (!rules || typeof rules !== 'object') invalid();
  if (!Array.isArray(rules) && Object.entries(rules).some(([phase,list]) =>
    !phases.includes(phase) || !Array.isArray(list))) invalid();
  const routes = Array.isArray(rules) ? rules : (rules.afterFiles ?? []);
  if (rules.beforeFiles?.length || rules.fallback?.length || routes.length !== 1) invalid();
  const route = routes[0];
  if (route?.source !== '/api/:path*' || route.destination !== 'http://api:8080/api/:path*' ||
      route.has != null || route.missing != null) invalid();
  return route.destination;
}

export function inventory(pkg, lock, mod, sum) {
  if (lock.lockfileVersion !== 3 || !lock.packages?.['']) fail('missing npm lock v3');
  for (const key of ['dependencies','devDependencies','optionalDependencies','peerDependencies']) {
    const sorted = x => JSON.stringify(Object.entries(x ?? {}).sort());
    if (sorted(pkg[key]) !== sorted(lock.packages[''][key])) fail('npm lock mismatch: '+key);
  }
  const npm = [];
  for (const [path,p] of Object.entries(lock.packages)) {
    if (!path) continue;
    if (!path.startsWith('node_modules/') || !p.version || p.link ||
        !/^https:\/\/registry\.npmjs\.org\/[^?#\s]+\.tgz$/.test(p.resolved ?? '') ||
        !/^sha512-[a-zA-Z0-9+/]{86}==$/.test(p.integrity ?? ''))
      fail('npm tarball or integrity outside policy: '+path);
    npm.push({path, version:p.version, integrity:p.integrity});
  }
  const go = [];
  if (/^\s*replace\b/m.test(mod)) fail('Go replacements require review');
  for (const line of mod.split(/\r?\n/)) {
    const m = line.match(/^\s*(?:require\s+)?(\S+)\s+(v\S+)(?:\s+\/\/.*)?\s*$/);
    if (!m) continue;
    const prefix = m[1]+' '+m[2]+' ';
    const digest = sum.split(/\r?\n/).find(s => s.startsWith(prefix))?.slice(prefix.length);
    if (!/^h1:[\w+/]{43}=$/.test(digest ?? '')) fail('missing Go checksum: '+m[1]);
    go.push({name:m[1],version:m[2],digest});
  }
  if (!npm.length || !go.length) fail('empty dependency inventory');
  return {npm,go};
}

// Emit a filename and reason only. Do not print matching bytes, even on failure.
export function scan(path, data) {
  if (/(^|\/)(?:\.env(?:\..+)?|[^/]+\.(?:key|p12|pfx|dump))$/i.test(path) && !path.endsWith('.env.example'))
    fail('private file: '+path);
  if (/-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----|\b(?:gh[pousr]_[a-zA-Z0-9]{30,}|github_pat_[\w]{40,}|AKIA[A-Z0-9]{16}|npm_[\w]{32,}|sk-proj-[\w-]{40,})\b/.test(data))
    fail('credential pattern: '+path);
}

export function check() {
  const paths = git('ls-files','-z').split('\0').filter(Boolean);
  const workflows = workflowInventory(paths);
  for (const p of paths) scan(p,readFileSync(p,'latin1'));
  const read = p => readFileSync(p,'utf8');
  const actions = workflow(read(ciWorkflow));
  for (const p of workflows) if (p !== ciWorkflow) productionWorkflow(p, read(p));
  const inputs = ['backend/go.mod','backend/go.sum','frontend/package.json','frontend/package-lock.json',
    'frontend/.nvmrc','frontend/next.config.ts',...workflows,'backend/Dockerfile','frontend/Dockerfile','deploy/docker-compose.yml'];
  const hashes = Object.fromEntries(inputs.map(path => [path,sha(readFileSync(path))]));
  const deps = inventory(JSON.parse(read(inputs[2])),JSON.parse(read(inputs[3])),read(inputs[0]),read(inputs[1]));
  return {hashes, actions, ...deps};
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const result = check();
  console.log('F30 policy passed. npm entries %d, Go requirements %d, pinned actions %d',
    result.npm.length,result.go.length,Object.keys(result.actions).length);
}
