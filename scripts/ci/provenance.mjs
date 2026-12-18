// F30 records the bytes actually built. Store evidence outside the checkout.
import {execFileSync} from 'node:child_process';
import {readFileSync,writeFileSync,mkdirSync,statSync} from 'node:fs';
import {resolve,basename,relative,isAbsolute} from 'node:path';
import {check,sha,webProxy} from './policy.mjs';

const [mode,kind,input,dir] = process.argv.slice(2);
if (!['record','verify'].includes(mode) || !['api','web','api-image','web-image'].includes(kind) || !dir)
  throw Error('usage: node scripts/ci/provenance.mjs record|verify api|web|api-image|web-image artifact evidence-directory');
const git = (...args) => execFileSync('git',args,{encoding:'utf8'}).trim();
const commit = git('rev-parse','HEAD');
if (process.env.GITHUB_SHA && commit !== process.env.GITHUB_SHA) throw Error('unexpected checkout');
if (git('status','--porcelain','--untracked-files=normal')) throw Error('clean checkout required');
const out = resolve(dir);
const rel = relative(process.cwd(),out);
if (!isAbsolute(rel) && !/^\.\.(?:[\\/]|$)/.test(rel)) throw Error('keep evidence outside checkout');
const file = resolve(out,kind+'.json');
const run = (cmd,...args) => execFileSync(cmd,args,{encoding:'utf8',maxBuffer:16*1024*1024}).trim();
const image = kind.endsWith('-image');
let artifact;
if (image) {
  // Inspect by tag once, then read from that immutable local ID to avoid a tag race.
  const id = run('docker','image','inspect','--format','{{.Id}}',input);
  if (!/^sha256:[a-f0-9]{64}$/.test(id)) throw Error('invalid Docker image identity');
  artifact = {name:input,sha256:id.slice(7)};
  if (kind === 'web-image') {
    const manifest = run('docker','run','--rm','--network=none','--read-only','--entrypoint','cat',
      id,'/app/.next/routes-manifest.json');
    artifact.apiRewrite = webProxy(JSON.parse(manifest));
  }
} else {
  if (!statSync(input).isFile() || !statSync(input).size) throw Error('empty artifact');
  artifact = {name:basename(input),sha256:sha(readFileSync(input)),bytes:statSync(input).size};
  if (kind === 'web') {
    artifact.apiRewrite = webProxy(JSON.parse(run('tar','-xOzf',resolve(input),'./.next/routes-manifest.json')));
  }
}
const identity = {schema:1,kind,commit,tree:git('rev-parse','HEAD^{tree}'),artifact,...check()};
if (mode === 'record') {
  const version = image ? run('docker','version','--format','{{.Server.Version}}') : kind === 'api' ? execFileSync('go',['version'],{encoding:'utf8'}).trim() : process.version;
  const report = {identity, version, platform:process.platform, arch:process.arch,
    run:process.env.GITHUB_RUN_ID ?? 'local', attempt:process.env.GITHUB_RUN_ATTEMPT ?? 'local'};
  mkdirSync(out,{recursive:true});
  writeFileSync(file,JSON.stringify(report,null,2)+'\n',{flag:'wx'});
} else {
  const expected = JSON.parse(readFileSync(file,'utf8'));
  if (JSON.stringify(expected.identity) !== JSON.stringify(identity)) throw Error('revision, dependency or artifact mismatch');
}
console.log(mode,kind,commit,artifact.sha256);
