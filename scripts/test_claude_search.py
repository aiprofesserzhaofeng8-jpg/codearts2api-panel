import importlib.util
import io
import json
import os
from pathlib import Path
import unittest
from unittest.mock import patch
import urllib.error

spec = importlib.util.spec_from_file_location('search_mcp', Path(__file__).with_name('claude-search-mcp.py'))
mcp = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mcp)

class SearchTests(unittest.TestCase):
    def test_external_and_native_requests(self):
        for provider in ('external', 'teleagent', 'mobileclaw', 'workbuddy'):
            with patch.dict(os.environ, {'CODEARTS_API_KEY':'secret-canary', 'CODEARTS_BASE_URL':'https://gateway.example', 'CODEARTS_SEARCH_PROVIDER':provider}), patch.object(mcp.urllib.request, 'build_opener') as build:
                build.return_value.open.return_value.__enter__.return_value.read.return_value = b'{"results":[{"url":"https://example.com"}]}'
                result = mcp.search({'query':'test query', 'max_results':3})
                req = build.return_value.open.call_args.args[0]
                body = json.loads(req.data)
                self.assertEqual(req.headers['Authorization'], 'Bearer secret-canary')
                self.assertEqual(body['max_results'], 3)
                self.assertEqual(result, [{'url':'https://example.com'}])
                if provider == 'external': self.assertEqual(body['query'], 'test query')
                else: self.assertEqual(body['model'], provider+'/cn/web-search')

    def test_errors_do_not_return_secrets_or_retry(self):
        with patch.dict(os.environ, {'CODEARTS_API_KEY':'secret-canary', 'CODEARTS_BASE_URL':'https://gateway.example'}), patch.object(mcp.urllib.request, 'build_opener') as build:
            build.return_value.open.side_effect = urllib.error.HTTPError('https://gateway.example', 403, 'secret-canary', {}, None)
            result = mcp.dispatch({'method':'tools/call','params':{'name':'web_search','arguments':{'query':'test query'}}})
            self.assertTrue(result['isError'])
            self.assertNotIn('secret-canary', str(result))
            self.assertEqual(build.return_value.open.call_count, 1)

    def test_stdio_discovery_and_notifications(self):
        messages = [{'id':1,'method':'initialize'}, {'method':'notifications/initialized'}, {'id':2,'method':'tools/list'}, {'id':3,'method':'unknown'}]
        with patch('sys.stdin', io.StringIO('\n'.join(json.dumps(m) for m in messages))), patch('sys.stdout', new_callable=io.StringIO) as out:
            mcp.main()
        rows = [json.loads(x) for x in out.getvalue().splitlines()]
        self.assertEqual(len(rows), 3)
        self.assertEqual(rows[1]['result']['tools'][0]['name'], 'web_search')
        self.assertEqual(rows[2]['error']['code'], -32601)

    def test_invalid_arguments_do_not_call_gateway(self):
        for args in ({'query':'x'}, {'query':'test','max_results':True}, {'query':'test','max_results':11}):
            with patch.object(mcp.urllib.request, 'build_opener') as build:
                result = mcp.dispatch({'method':'tools/call','params':{'name':'web_search','arguments':args}})
                self.assertTrue(result['isError'])
                build.assert_not_called()
