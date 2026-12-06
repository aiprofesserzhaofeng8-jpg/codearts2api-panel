// Exercise the shipped refreshModels hook with an isolated Pi directory.
import assert from 'node:assert/strict';
import {registerHooks} from 'node:module';
import {mkdtempSync, writeFileSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
const folder=mkdtempSync(join(tmpdir(),'pi-declared-'));
const base='http://localhost:12345/v1';
const id='trae/cn/minimax-m4';
try {
  const module='export const getAgentDir = () => '+JSON.stringify(folder);
  registerHooks({resolve(name,ctx,next) {
    return name==='@earendil-works/pi-coding-agent'
      ? {url:'data:text/javascript,'+encodeURIComponent(module),shortCircuit:true} : next(name,ctx);
  }});
  writeFileSync(join(folder,'models.json'),JSON.stringify({providers:{codearts:{api:'openai-completions',baseUrl:base,models:[]}}}));
  const {default:register}=await import('./codearts-models.ts');
  let provider;
  register({on(){},registerProvider(_id,p){provider=p}});
  const levels=['low','medium','high','xhigh','max'];
  globalThis.fetch=async()=>Response.json({data:[{id,client_profile:{context_window:32768,max_output_tokens:4096},
    reasoning_control:{version:1,mode:'legacy',capability:{controls:{chat_completions:{status:'declared',disable:'unsupported',effort_levels:levels}}}}}]});
  const [model]=await provider.refreshModels({allowNetwork:true,baseUrl:base,credential:{type:'api_key',key:'fixture'},signal:new AbortController().signal});
  assert.equal(model.reasoning,true);
  assert.equal(model.compat.supportsReasoningEffort,true);
  assert.equal(model.thinkingLevelMap.off,null);
  assert.deepEqual(Object.values(model.thinkingLevelMap).filter(Boolean),levels);
  console.log('PASS Pi model discovery: declared M4 five levels, off hidden');
} finally {rmSync(folder,{recursive:true,force:true})}
