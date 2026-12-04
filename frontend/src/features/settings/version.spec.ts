// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest';
import { flushPromises } from '@vue/test-utils';
import { configureClient, disposeClient } from '../../api/client';
import { beginLifetime, endLifetime } from '../../shared/lifecycle';
import { mountVersion, versionView, requestVersionAction } from './version';
afterEach(()=>{disposeClient();endLifetime();vi.unstubAllGlobals();document.body.textContent='';});
function mount(){configureClient(()=>{});beginLifetime();mountVersion();}
it('shows actual build and explicitly checks updates without writing settings',async()=>{
 vi.stubGlobal('fetch',vi.fn((url:string)=>Promise.resolve(new Response(JSON.stringify({current:'v0.3.1',state:url.includes('?')?'available':'unchecked',latest:url.includes('?')?'v0.4.0':undefined,message:url.includes('?')?'有新版本':'点击检查更新',url:'https://evil.invalid'})))));
 mount();await flushPromises();expect(versionView.current).toBe('v0.3.1');
 requestVersionAction('check');await flushPromises();
 expect(versionView.latest).toContain('v0.4.0');expect(versionView.url).toBe('https://github.com/aiprofesserzhaofeng8-jpg/codearts2api-panel/releases');
 expect(vi.mocked(fetch).mock.calls.map(x=>x[0])).toEqual(['/admin/api/version','/admin/api/version?check=1']);
});
it('ignores an obsolete response after logout',async()=>{
 let resolve!:(value:Response)=>void;vi.stubGlobal('fetch',vi.fn(()=>new Promise<Response>(done=>resolve=done)));
 mount();const current=versionView.current;disposeClient();endLifetime();document.body.textContent='';resolve(new Response(JSON.stringify({current:'obsolete',message:'obsolete'})));await flushPromises();expect(versionView.current).toBe(current);
});

it('prepares the checked version and waits for a separate restart command',async()=>{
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
 expect(versionView.latest).toBe('');
 requestVersionAction('check');await flushPromises();expect(versionView.latest).toBe('v1.1.0');
 requestVersionAction('update');await flushPromises();expect(versionView.maintenance.phase).toBe('ready');
 expect(writes).toEqual(['/admin/api/version/update v1.1.0']);
 requestVersionAction('restart');await flushPromises();
 expect(writes[1]).toBe('/admin/api/version/restart v1.1.0');
});
