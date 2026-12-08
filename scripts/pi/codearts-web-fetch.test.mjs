import assert from 'node:assert/strict';
import { once } from 'node:events';
import http from 'node:http';
import { registerHooks } from 'node:module';
import { test, before, after } from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';

const modules = {
  typebox: 'export const Type = new Proxy({}, {get: () => (...args) => args})',
  '@earendil-works/pi-tui': 'export class Text {constructor(text){this.text=text}}',
};
registerHooks({resolve(name, ctx, next) {
  return Object.hasOwn(modules,name) ? {shortCircuit:true,url:'data:text/javascript,' + encodeURIComponent(modules[name])} : next(name,ctx);
}});
const {publicAddress, publicLookup, checkedURL, fetchPage, decodeBody, default:register} = await import('./codearts-web-fetch.ts');
const blocked = ['0.0.0.0','10.1.2.3','100.64.0.0','100.127.255.255','127.7.8.9','169.254.1.2',
  '172.31.255.255','192.0.0.1','192.0.2.1','192.88.99.1','192.168.0.1','198.18.0.0','198.19.255.255',
  '198.51.100.1','203.0.113.1','224.0.0.1','239.255.255.255','240.0.0.1','255.255.255.255',
  '::','::1','::10.0.0.1','::ffff:127.0.0.1','fc00::1','fd12::1','fe80::1','fec0::1','ff02::1',
  '2001:db8::1','2001:2::1','2001::1','3fff:fff::1','2002:c0a8:0101::1','64:ff9b::a00:1','64:ff9b:1::1'];
test('blocks special networks including literal and embedded IPs', () => {
  for (const ip of blocked) {
    assert.equal(publicAddress(ip),false,ip);
    assert.throws(()=>checkedURL('http://'+(ip.includes(':')?'['+ip+']':ip)),/Non-public/,ip);
  }
  for (const ip of ['8.8.8.8','100.128.0.1','2606:4700::1111','::ffff:8.8.8.8','2002:0808:0808::1','64:ff9b::808:808'])
    assert.equal(publicAddress(ip),true,ip);
  for (const value of ['http://user@example.com','https://user:pw@example.com','file:///tmp/test','ftp://example.com']) assert.throws(()=>checkedURL(value));
  assert.throws(()=>checkedURL('http://2130706433'),/Non-public/);
});
test('lookup validates all answers before respecting callback shape and family', async () => {
  const rows = [{address:'8.8.8.8',family:4},{address:'2606:4700::1111',family:6}];
  const call = (opts) => new Promise((resolve,reject)=>publicLookup({resolve:async(host,options)=>{
    assert.deepEqual(options,{all:true}); return rows;
  }})('fixture',opts,(e,...args)=>e?reject(e):resolve(args)));
  assert.deepEqual(await call({all:true}),[rows]);
  assert.deepEqual(await call({all:false,family:6}),['2606:4700::1111',6]);
  rows.push({address:'10.0.0.1',family:4}); await assert.rejects(call({all:false,family:6}),/Non-public/);
});
let server, base;
const html='<h2>Title &amp; more</h2><form>private</form><script>evil</script><style>evil</style><noscript>evil</noscript><svg>evil</svg><iframe>evil</iframe><p>Visit <a href="/a">A</a></p><ul><li>One</li></ul><pre>  line\n  two</pre><code>x</code>';
before(async()=>{
  server=http.createServer(async(req,res)=>{
    assert.equal(req.headers['accept-encoding'],'identity');
    assert.equal(req.headers.cookie,undefined); assert.equal(req.headers.authorization,undefined);
    const path=req.url;
    if (path==='/host') {res.setHeader('Content-Type','text/plain');res.end(req.headers.host);return;}
    if (path.startsWith('/slow')) await delay(80);
    if (path==='/wait') {res.writeHead(200,{'Content-Type':'text/plain'});res.write('part');return;}
    if (path==='/redirect'||path==='/loop'||path==='/private'||path==='/slow1') {
      res.writeHead(302,{Location:({'/redirect':'/html','/loop':'/loop','/private':'http://10.0.0.1/','/slow1':'/slow2'})[path]});res.end();return;
    }
    if(path==='/huge'){res.writeHead(200,{'Content-Type':'text/plain'});res.write(Buffer.alloc(5*1024*1024+1));return;}
    if(path==='/gbk'){res.setHeader('Content-Type','text/html');res.end(Buffer.concat([Buffer.from('<meta charset=gbk>'),Buffer.from([0xd6,0xd0,0xce,0xc4])]));return;}
    res.setHeader('Content-Type',path==='/pdf'?'application/pdf':path==='/long'?'text/plain':'text/html');
    if(path==='/gzip')res.setHeader('Content-Encoding','gzip');
    res.end(path==='/long'?'😀'.repeat(1500):html);
  }).listen(0,'127.0.0.1'); await once(server,'listening');base='http://127.0.0.1:'+server.address().port;
});
after(()=>{server.closeAllConnections();server.close();});
const options={allowed: ip=>ip==='127.0.0.1'||publicAddress(ip)};
const get=(path,params={},signal,opts={})=>fetchPage({url:base+path,...params},signal,{...options,...opts});
test('reads pages, links, raw HTML, encodings and Unicode pages', async()=>{
  const md=await get('/redirect');assert.equal(md.details.url,base+'/html');assert.equal(md.details.status,200);
  assert.match(md.content[0].text,/## Title & more/);assert.ok(md.content[0].text.includes('[A]('+base+'/a)'));
  assert.match(md.content[0].text,/- One/);assert.match(md.content[0].text,/  line\n  two/);
  assert.doesNotMatch(md.content[0].text,/evil|private/);
  const plain=await get('/html',{format:'text'});assert.ok(plain.content[0].text.includes('A ('+base+'/a)'));assert.doesNotMatch(plain.content[0].text,/##|~~~/);
  assert.ok((await get('/html',{format:'html'})).content[0].text.endsWith(html));
  assert.match((await get('/gbk')).content[0].text,/中文/);
  assert.equal(decodeBody(Buffer.from('中文'),'text/plain;charset=fake'),'中文');
  const one=await get('/long',{max_chars:1000}), two=await get('/long',{start:one.details.next_start});
  assert.equal(one.details.total,1500);assert.equal(one.details.end,1000);assert.equal(two.details.more,false);
  assert.ok(two.content[0].text.endsWith('\n'+'😀'.repeat(500)));
});
test('enforces redirects, media types, streaming cap, total deadline and cancellation', async()=>{
  for(const [path,error] of [['/private',/Non-public/],['/loop',/redirects/],['/pdf',/content type/],['/gzip',/Compressed/],['/huge',/5 MiB/]])await assert.rejects(get(path),error);
  await assert.rejects(get('/slow1',{},undefined,{timeoutMs:125}),/abort|timeout/i);
  const controller=new AbortController();const pending=get('/wait',{},controller.signal);await delay(30);controller.abort();await assert.rejects(pending,/abort/i);
  await assert.rejects(fetchPage({url:base}),/Non-public/);
});
test('connects using the vetted DNS answer while retaining the original host', async () => {
  const url = base.replace('127.0.0.1','fixture.test')+'/host';
  const resolve = async () => [{address:'127.0.0.1',family:4}];
  await assert.rejects(fetchPage({url},undefined,{resolve}),/Non-public/);
  const result = await fetchPage({url},undefined,{...options,resolve});
  assert.ok(result.content[0].text.endsWith(new URL(url).host));
});
test('registers fetch independently and skips duplicates',()=>{
  let tool, start, warning;
  register({on:(event,cb)=>{assert.equal(event,'session_start');start=cb;},registerTool:t=>tool=t,getAllTools:()=>tool?[tool]:[]});
  const context={ui:{notify:msg=>warning=msg}};start({},context);assert.equal(tool.name,'web_fetch');start({},context);assert.match(warning,/already registered/);
});
