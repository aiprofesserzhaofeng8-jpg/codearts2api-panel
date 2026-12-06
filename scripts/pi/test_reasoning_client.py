#!/usr/bin/env python3
"""Exercise the installed Pi process against a local synthetic OpenAI endpoint."""
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

root = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('connect', root / 'scripts/connect-client.py')
connect = importlib.util.module_from_spec(spec)
spec.loader.exec_module(connect)
requests = []
class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        body['_fixture_authorization'] = self.headers.get('Authorization')
        requests.append(body)
        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.end_headers()
        self.wfile.write(b'data: {"id":"fixture","choices":[{"index":0,"delta":{"content":"391"},"finish_reason":"stop"}]}\n\ndata: {"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":1,"total_tokens":6}}\n\ndata: [DONE]\n\n')

server = ThreadingHTTPServer(('127.0.0.1',0),Handler)
threading.Thread(target=server.serve_forever,daemon=True).start()
try:
    with tempfile.TemporaryDirectory(prefix='pi-reasoning-') as folder:
        env = {**os.environ,'CODEARTS_API_KEY':'fixture-key','PI_OFFLINE':'1'}
        profile={'model':'reasoning-fixture','context_window':32768,'max_output_tokens':4096,'compaction':{'reserve_tokens':8192,'keep_recent_tokens':4096},'pi_summary_adapter':False,
                 'reasoning_control':{'version':1,'mode':'validated','capability':{'controls':{'chat_completions':{'status':'supported','effort_levels':['low','high','max'],'disable':'unsupported'}}}}}
        cmd=connect.build_launch('pi',f'http://127.0.0.1:{server.server_port}',profile,Path(folder),env)
        scenarios = [('low','low'),('high','high'),('max','max'),('medium','high'),('xhigh','max'),('off','low')]
        if os.environ.get('CODEARTS_TEST_R4') == '1':
            control=profile['reasoning_control']['capability']['controls']['chat_completions']
            control.update(effort_levels=['low','medium','high','xhigh','max'],disable='supported',disable_effort='none')
            cmd=connect.build_launch('pi',f'http://127.0.0.1:{server.server_port}',profile,Path(folder),env)
            scenarios=[('medium','medium'),('xhigh','xhigh'),('off','none')]
        if os.environ.get('CODEARTS_TEST_DECLARED') == '1':
            profile['model'] = 'trae/cn/minimax-m4'
            profile['reasoning_control']['mode'] = 'legacy'
            profile['reasoning_control']['capability']['controls']['chat_completions'].update(
                status='declared', effort_levels=['low','medium','high'])
            cmd = connect.build_launch('pi', f'http://127.0.0.1:{server.server_port}', profile, Path(folder), env)
            scenarios = [(level, level) for level in ('low','medium','high')]
        for selected,expected in scenarios:
            before=len(requests)
            result=subprocess.run(cmd+['--thinking',selected,'--print','--no-session','--no-tools','--no-extensions','--no-mcp','--no-skills','--no-prompt-templates','--no-context-files','--offline','What is 17*23?'],env=env,cwd=folder,text=True,capture_output=True,timeout=45)
            assert result.returncode==0,(selected,result.stderr)
            assert len(requests)==before+1,(selected,'unexpected request count')
            assert requests[-1]['_fixture_authorization']=='Bearer fixture-key','Pi did not resolve gateway credential reference'
            assert requests[-1].get('reasoning_effort')==expected,(selected,requests[-1].get('reasoning_effort'))
            assert '391' in result.stdout,(selected,'missing result')
            print(f'PASS Pi {selected} -> reasoning_effort={expected}')
finally:
    server.shutdown()
    server.server_close()
