// Exercise installed Pi's public AgentSession against loopback OpenAI SSE.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const core = join(execFileSync('npm', ['root', '-g'], { encoding: 'utf8' }).trim(),
  '@earendil-works/pi-coding-agent/dist/core');
const load = name => import(pathToFileURL(join(core, name + '.js')));
const { createAgentSession } = await load('sdk');
const { SessionManager } = await load('session-manager');
const { SettingsManager } = await load('settings-manager');
const { ModelRuntime } = await load('model-runtime');
const { DefaultResourceLoader } = await load('resource-loader');
const { shouldCompact } = await load('compaction/compaction');
const cwd = mkdtempSync(join(tmpdir(), 'pi-compaction-'));
let summaries = 0, sawToolResult = false, overflow = false;
const api = createServer(async (req, res) => {
  let data = '';
  for await (const chunk of req) data += chunk;
  const { messages } = JSON.parse(data);
  const last = messages.at(-1);
  const summary = messages.some(m => m.role === 'system' && /summari[sz]/i.test(JSON.stringify(m.content)));
  if (JSON.stringify(last.content).includes('INTERRUPT_FIXTURE')) {
    res.writeHead(200, {'Content-Type':'text/event-stream'});
    res.flushHeaders();
    setImmediate(() => res.destroy());
    return;
  }
  let usage = { prompt_tokens: 5372, completion_tokens: 591, total_tokens: 5963, prompt_tokens_details: {cached_tokens: 5120} };
  let delta = { content: 'OK' }, finish = 'stop';
  if (summary) {
    summaries++;
    delta = {content: 'Checkpoint: preserve fixture FILE_MARKER.'};
  } else if (last.role === 'tool') {
    sawToolResult ||= JSON.stringify(last.content).includes('FILE_MARKER');
  } else if (JSON.stringify(last.content).includes('READ_FIXTURE')) {
    delta = {tool_calls:[{index:0,id:'call_read',type:'function',function:{name:'read',arguments:'{"path":"fixture.txt"}'}}]};
    finish = 'tool_calls';
    usage = {prompt_tokens:7000,completion_tokens:78,total_tokens:7078};
  } else if (overflow && JSON.stringify(last.content).includes('CROSS_BOUNDARY')) {
    usage = {prompt_tokens:978944,completion_tokens:1,total_tokens:978945};
  }
  res.writeHead(200, {'Content-Type':'text/event-stream'});
  const emit = (choices, extra = {}) => res.write('data: ' + JSON.stringify({
    id:'fixture', object:'chat.completion.chunk', model:'fixture', created:1, choices, ...extra,
  }) + '\n\n');
  emit([{index:0,delta:{role:'assistant', ...delta},finish_reason:null}]);
  emit([{index:0,delta:{},finish_reason:finish}]);
  emit([], {usage});
  res.end('data: [DONE]\n\n');
});
await new Promise(resolve => api.listen(0, '127.0.0.1', resolve));
let session;
try {
  process.env.PI_OFFLINE = '1';
  const modelPath = join(cwd, 'models.json');
  writeFileSync(modelPath, JSON.stringify({providers:{fixture:{api:'openai-completions',
    baseUrl:'http://127.0.0.1:' + api.address().port + '/v1', apiKey:'fixture-key',
    models:[{id:'fixture',name:'fixture',contextWindow:1048576,maxTokens:65536}]}}}));
  writeFileSync(join(cwd,'fixture.txt'), 'FILE_MARKER');
  const manager = SessionManager.inMemory(cwd);
  const settings = SettingsManager.inMemory({compaction:{enabled:true,reserveTokens:69632,keepRecentTokens:12000},retry:{enabled:false}});
  const runtime = await ModelRuntime.create({authPath:join(cwd,'auth.json'),modelsPath:modelPath,allowModelNetwork:false,refreshOnCreate:false});
  const model = runtime.getModel('fixture','fixture');
  const loader = new DefaultResourceLoader({cwd,agentDir:cwd,settingsManager:settings,noExtensions:true,
    disabledBuiltinExtensions:['mcp'],noSkills:true,noThemes:true,noPromptTemplates:true,noContextFiles:true,systemPrompt:'Exercise the local fixture.'});
  await loader.reload();
  ({session} = await createAgentSession({cwd,agentDir:cwd,model,modelRuntime:runtime,thinkingLevel:'off',
    tools:['read'],sessionManager:manager,settingsManager:settings,resourceLoader:loader}));
  const budget = settings.getCompactionSettings(model);
  assert.equal(shouldCompact(978944,model.contextWindow,budget), false);
  assert.equal(shouldCompact(978945,model.contextWindow,budget), true);
  // Supply enough old material for Pi to split off a summary while retaining the latest tool turn.
  await session.prompt('archive ' + 'historical build log. '.repeat(3200));
  await session.prompt('middle ' + 'recent archived log '.repeat(2800));
  await session.prompt('READ_FIXTURE');
  await session.prompt('hello again');
  assert.ok(sawToolResult, JSON.stringify(manager.buildSessionContext().messages).slice(-1600));
  assert.equal(summaries, 0);
  assert.equal(manager.buildSessionContext().messages.at(-1).usage.totalTokens, 5963);
  await session.prompt('INTERRUPT_FIXTURE');
  assert.equal(manager.buildSessionContext().messages.at(-1).stopReason, 'error');
  await session.prompt('continue after the interrupted stream');
  assert.equal(summaries, 0);
  // Cross the real Kimi boundary using synthetic provider usage.

  overflow = true;
  await session.prompt('CROSS_BOUNDARY');
  await session.prompt('hello after the checkpoint');
  assert.equal(summaries, 1, JSON.stringify({window:session.model.contextWindow, events:manager.getBranch().map(e=>[e.type,e.message?.role,e.message?.usage?.totalTokens])}));
  const branch = manager.getBranch();
  assert.equal(branch.filter(e=>e.type==='compaction').length,1);
  assert.ok(manager.buildSessionContext().messages.some(m => m.role==='toolResult' && JSON.stringify(m.content).includes('FILE_MARKER')));
  console.log('Pi: 7078 + 5963 with tool result: 0 compactions; threshold crossing: 1 checkpoint; next turn: 0');
} finally {
  await session?.dispose();
  api.closeAllConnections();
  await new Promise(resolve => api.close(resolve));
  rmSync(cwd, {recursive:true,force:true});
}
