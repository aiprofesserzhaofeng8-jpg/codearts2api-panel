"""Opt-in real Claude Code process test against an isolated fake gateway."""
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

spec = importlib.util.spec_from_file_location('connect', Path(__file__).with_name('connect-client.py'))
connect = importlib.util.module_from_spec(spec)
spec.loader.exec_module(connect)

@unittest.skipUnless(os.environ.get('CODEARTS_TEST_CLAUDE') == '1' and shutil.which('claude'), 'opt-in installed Claude Code test')
class ClaudeClientTests(unittest.TestCase):
    def test_effort_image_and_search_roundtrip(self):
        seen, searches = [], []
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args): pass
            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
                if self.path == '/v1/search':
                    searches.append(body)
                    self.send_response(200); self.send_header('Content-Type', 'application/json'); self.end_headers()
                    self.wfile.write(b'{"results":[{"title":"Fixture source","url":"https://example.com/source","snippet":"SEARCH_CANARY"}]}')
                    return
                seen.append(body)
                tools = [t['name'] for t in body.get('tools', [])]
                name = next((n for n in tools if n.endswith('web_search') and n.startswith('mcp__')), None)
                result = any(part.get('type') == 'tool_result' for m in body.get('messages', []) if isinstance(m.get('content'), list) for part in m['content'])
                self.send_response(200); self.send_header('Content-Type', 'text/event-stream'); self.end_headers()
                events = [('message_start', {'type':'message_start','message':{'id':'msg_fixture','type':'message','role':'assistant','model':body['model'],'content':[],'usage':{'input_tokens':10,'output_tokens':0}}})]
                if not result and name:
                    block = {'type':'tool_use','id':'call_search','name':name,'input':{}}
                    delta = {'type':'input_json_delta','partial_json':json.dumps({'query':'fixture search','max_results':3})}
                    stop = 'tool_use'
                else:
                    block = {'type':'text','text':''}
                    delta = {'type':'text_delta','text':'CLAUDE_FIXTURE_PASS'}
                    stop = 'end_turn'
                events += [('content_block_start',{'type':'content_block_start','index':0,'content_block':block}),
                           ('content_block_delta',{'type':'content_block_delta','index':0,'delta':delta}),
                           ('content_block_stop',{'type':'content_block_stop','index':0}),
                           ('message_delta',{'type':'message_delta','delta':{'stop_reason':stop,'stop_sequence':None},'usage':{'output_tokens':10}}),
                           ('message_stop',{'type':'message_stop'})]
                for event, value in events:
                    self.wfile.write(('event: '+event+'\ndata: '+json.dumps(value)+'\n\n').encode())
        server = ThreadingHTTPServer(('127.0.0.1',0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as tmp:
                env = {k:v for k,v in os.environ.items() if not k.startswith(('CLAUDE_', 'ANTHROPIC_'))}
                env.update(CODEARTS_API_KEY='fixture', CLAUDE_CONFIG_DIR=tmp, CODEARTS_SEARCH_PROVIDER='external', ENABLE_TOOL_SEARCH='false')
                profile = {'model':'gateway-fixture','context_window':65536,'max_output_tokens':1024,'compaction':{},'claude_code':{'effort_control':True,'effort_levels':['low','medium','high','xhigh','max']}}
                cmd = connect.build_launch('claude', 'http://127.0.0.1:'+str(server.server_port), profile, Path(tmp), env)
                env['ANTHROPIC_API_KEY'] = env.pop('ANTHROPIC_AUTH_TOKEN')
                # PNG fixture; no real user images or credentials enter the test.
                png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII='
                message = {'type':'user','message':{'role':'user','content':[{'type':'text','text':'Use web_search and inspect this image.'},{'type':'image','source':{'type':'base64','media_type':'image/png','data':png}}]}}
                for level in ('low', 'medium', 'high', 'xhigh', 'max'):
                    seen.clear(); searches.clear()
                    run_cmd = cmd + ['--bare','--effort',level,'-p','--input-format','stream-json','--output-format','stream-json','--verbose','--no-session-persistence','--tools','','--allowedTools','mcp__codearts-search__web_search']
                    proc = subprocess.run(run_cmd, input=json.dumps(message)+'\n', env=env, cwd=tmp, text=True, capture_output=True, timeout=90)
                    self.assertEqual(proc.returncode, 0, proc.stderr[-1000:])
                    self.assertIn('CLAUDE_FIXTURE_PASS', proc.stdout)
                    self.assertEqual(len(searches), 1)
                    self.assertEqual(searches[0]['query'], 'fixture search')
                    main = [b for b in seen if any(t['name'].startswith('mcp__') for t in b.get('tools', []))]
                    self.assertEqual([b.get('output_config', {}).get('effort') for b in main], [level]*2)
                    self.assertIn('"type": "image"', json.dumps(main[0]['messages']))
                    self.assertIn('SEARCH_CANARY', json.dumps(main[-1]['messages']))
        finally:
            server.shutdown(); server.server_close(); thread.join()

if __name__ == '__main__': unittest.main()
