"""Opt-in installed Codex test: builtin web.run, no MCP and no real upstream."""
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

@unittest.skipUnless(os.environ.get('CODEARTS_TEST_CODEX') == '1' and shutil.which('codex'), 'opt-in installed Codex test')
class CodexSearchTests(unittest.TestCase):
    def test_builtin_search_roundtrip(self):
        seen, searches = [], []
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args): pass
            def do_GET(self):
                self.send_response(200); self.send_header('Content-Type', 'application/json'); self.end_headers()
                self.wfile.write(b'{"data":[]}')
            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
                if self.path == '/v1/alpha/search':
                    searches.append(body)
                    self.send_response(200); self.send_header('Content-Type', 'application/json'); self.end_headers()
                    self.wfile.write(b'{"output":"SEARCH_CANARY https://example.org/paper","results":[{"type":"text_result","ref_id":"turn0search0","url":"https://example.org/paper","title":"Paper"}]}')
                    return
                seen.append(body)
                item = {'type':'function_call', 'id':'fc_search', 'call_id':'call_search', 'namespace':'web', 'name':'run',
                        'arguments':json.dumps({'search_query':[{'q':'paper'}], 'response_length':'short'})}
                if searches:
                    item = {'type':'message','id':'msg_result','role':'assistant','status':'completed','content':[{'type':'output_text','text':'CODEX_SEARCH_PASS','annotations':[]}]}
                response = {'id':'resp_fixture','object':'response','created_at':1,'model':body['model'],'status':'completed','output':[item],
                            'usage':{'input_tokens':1,'output_tokens':1,'total_tokens':2}}
                self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
                for typ, data in [('response.created', {'response':{**response,'status':'in_progress','output':[]}}),
                                  ('response.output_item.added', {'output_index':0,'item':item}),
                                  ('response.output_item.done', {'output_index':0,'item':item}),
                                  ('response.completed', {'response':response})]:
                    self.wfile.write(('event: '+typ+'\ndata: '+json.dumps({'type':typ, **data})+'\n\n').encode())
        server = ThreadingHTTPServer(('127.0.0.1',0),Handler)
        thread = threading.Thread(target=server.serve_forever,daemon=True); thread.start()
        try:
            with tempfile.TemporaryDirectory() as tmp:
                env = {**os.environ,'CODEARTS_API_KEY':'fixture','CODEX_HOME':tmp}
                profile = {'model':'gateway-fixture','context_window':65536,'max_output_tokens':4096,
                           'compaction':{'trigger_tokens':45000},'codex':{'standalone_web_search':True},
                           'reasoning_control':{'mode':'validated','default_effort':'high',
                             'capability':{'controls':{'responses':{'status':'supported','effort_levels':['low','medium','high','xhigh','max']}}}}}
                cmd = connect.build_launch('codex','http://127.0.0.1:'+str(server.server_port),profile,Path(tmp),env)
                cmd += ['exec','--ignore-user-config','--skip-git-repo-check','--ephemeral','--sandbox','read-only','-c','mcp_servers={}',
                        '--json','Search for paper using the built-in web tool.']
                proc = subprocess.run(cmd,env=env,cwd=tmp,text=True,capture_output=True,timeout=45,stdin=subprocess.DEVNULL)
                self.assertEqual(proc.returncode,0,proc.stderr[-1000:])
                self.assertIn('CODEX_SEARCH_PASS',proc.stdout)
                self.assertIn('"type":"web_search"',proc.stdout)
                self.assertEqual(len(searches),1)
                self.assertEqual(searches[0]['commands']['search_query'],[{'q':'paper'}])
                self.assertEqual(len(seen),2)
                self.assertTrue(all(b.get('reasoning', {}).get('effort') == 'high' for b in seen))
                self.assertIn('SEARCH_CANARY',json.dumps(seen[-1]['input']))
                self.assertTrue(any(t.get('type')=='namespace' and t.get('name')=='web' for t in seen[0]['tools']))
                self.assertFalse(any('mcp__' in json.dumps(t) for b in seen for t in b['tools']))
        finally:
            server.shutdown(); server.server_close(); thread.join()

if __name__ == '__main__': unittest.main()
