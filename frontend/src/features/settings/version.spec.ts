// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { configureClient, disposeClient } from '../../api/client';
import { beginLifetime, endLifetime } from '../../shared/lifecycle';
import { mountVersion } from './version';
afterEach(()=>{disposeClient();endLifetime();vi.unstubAllGlobals();document.body.textContent='';});
function mount(){document.body.innerHTML='<button id="checkVersion"></button><span id="runningVersion"></span><p id="versionMessage"></p><a id="releaseLink"></a>';configureClient(()=>{});beginLifetime();mountVersion();}
it('shows actual build and explicitly checks updates without writing settings',async()=>{
 vi.stubGlobal('fetch',vi.fn((url:string)=>Promise.resolve(new Response(JSON.stringify({current:'v0.3.1',latest:url.includes('?')?'v0.4.0':undefined,message:url.includes('?')?'有新版本':'点击检查更新',url:'https://evil.invalid'})))));
 mount();await flushPromises();expect(document.querySelector('#runningVersion')!.textContent).toBe('v0.3.1');
 (document.querySelector('#checkVersion') as HTMLButtonElement).click();await flushPromises();
 expect(document.querySelector('#versionMessage')!.textContent).toContain('v0.4.0');expect((document.querySelector('#releaseLink') as HTMLAnchorElement).href).toBe('https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/releases');
 expect(vi.mocked(fetch).mock.calls.map(x=>x[0])).toEqual(['/admin/api/version','/admin/api/version?check=1']);
});
it('ignores an obsolete response after logout',async()=>{
 let resolve!:(value:Response)=>void;vi.stubGlobal('fetch',vi.fn(()=>new Promise<Response>(done=>resolve=done)));
 mount();const current=document.querySelector('#runningVersion')!;disposeClient();endLifetime();document.body.textContent='';resolve(new Response(JSON.stringify({current:'obsolete',message:'obsolete'})));await flushPromises();expect(current.textContent).toBe('');
});

it('prepares the checked version and waits for a separate restart command',async()=>{
 document.body.innerHTML='<button id="checkVersion"></button><button id="prepareUpdate"></button><button id="restartPanel"></button><b id="runningVersion"></b><p id="versionMessage"></p><p id="maintenanceMessage"></p><a id="releaseLink"></a>';
 let phase='idle';const writes:string[]=[];
 vi.stubGlobal('fetch',vi.fn((url:string,options:RequestInit)=>{
   if(options.method==='POST'){
     const target=JSON.parse(options.body as string).target;writes.push(url+' '+target);
     phase=url.endsWith('/update')?'ready':'restarting';
     return Promise.resolve(Response.json({phase,target:'v1.1.0'}));
   }
   return Promise.resolve(Response.json({instance:'boot',current:'v1.0.0',latest:'v1.1.0',state:url.includes('?')?'available':'unchecked',message:'',url:'',maintenance:{phase}}));
 }));
 configureClient(()=>{});beginLifetime();mountVersion();await flushPromises();
 const update=document.querySelector<HTMLButtonElement>('#prepareUpdate')!;
 expect(update.hidden).toBe(true);
 document.getElementById('checkVersion')!.click();await flushPromises();expect(update.hidden).toBe(false);
 update.click();await flushPromises();expect(document.querySelector('#maintenanceMessage')!.textContent).toContain('新版已准备好');
 expect(writes).toEqual(['/admin/api/version/update v1.1.0']);
 document.getElementById('restartPanel')!.click();await flushPromises();
 expect(writes[1]).toBe('/admin/api/version/restart v1.1.0');
});
