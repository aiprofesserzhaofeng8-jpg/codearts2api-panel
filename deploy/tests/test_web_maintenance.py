import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

if os.name == 'posix':
    import sys
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
    import web_maintenance as web


@unittest.skipUnless(os.name == 'posix', 'systemd worker')
class MaintenanceTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.directory = self.root / 'web-maintenance'
        self.directory.mkdir()
        (self.root / 'current').mkdir()
        (self.root / 'current/manifest.json').write_text('{"version":"v1.0.0-local.20261130"}')
        self.cfg = {'unit': 'codearts2api-test.service', 'port': 10000}

    def request(self, action, target=''):
        replies = []
        web.handle(self.root, self.cfg, {'action': action, 'target': target}, replies.append)
        return replies[0]

    def test_prepare_waits_for_restart_and_survives_client_disconnect(self):
        target = 'v1.0.0'
        with patch.object(web, 'prepare') as prepare, patch.object(web, 'apply') as apply:
            def while_preparing(*args):
                self.assertEqual(self.request('status')['phase'], 'preparing')
                self.assertEqual(self.request('restart')['error'], 'busy')
            prepare.side_effect = while_preparing
            web.handle(self.root, self.cfg, {'action':'update', 'target':target},
                       lambda value: (_ for _ in ()).throw(BrokenPipeError()))
            self.assertEqual(self.request('status'), {'phase':'ready','target':target})
            self.assertEqual(self.request('restart', 'v9.9.9')['error'], 'invalid')
            apply.assert_not_called()
            self.assertEqual(self.request('restart', target)['phase'], 'restarting')
            apply.assert_called_once_with(self.root, self.directory, target)
            self.assertEqual(self.request('status')['phase'], 'done')

    def test_restart_current_and_failed_download(self):
        with patch.object(web, 'restart') as restart, patch.object(web, 'prepare', side_effect=OSError):
            self.request('restart')
            restart.assert_called_once_with(self.root, self.cfg)
            self.assertEqual(self.request('update','v0.9.9')['error'], 'invalid')
            self.assertEqual(self.request('update','../other')['error'], 'invalid')
            with self.assertRaises(OSError):
                self.request('update','v1.1.0')
            self.assertEqual(self.request('status')['phase'], 'failed')
            self.assertEqual(self.request('restart','v1.1.0')['error'], 'invalid')

    def test_verified_package_passed_to_migration_tool(self):
        target = 'v1.1.0'
        def commands(args):
            if 'download' in args:
                out = Path(args[args.index('--output')+1])
                out.mkdir()
                name = 'codearts2api-panel-v1.1.0-linux-amd64.tar.gz'
                (out/'SHA256SUMS').write_text('a'*64+'  '+name+'\n')
            else:
                self.assertEqual(args[:5], ['/usr/bin/python3','-I',str(self.directory/'staged/panelctl.py'),'upgrade','--root'])
                self.assertIn('--migrate-schema',args)
                self.assertEqual(args[args.index('--sha256')+1], 'a'*64)
                (self.root/'current/manifest.json').write_text(json.dumps({'version':target}))
        with patch.object(web,'run_command',side_effect=commands),patch.object(web.platform,'machine',return_value='x86_64'):
            self.request('update',target)
            self.request('restart',target)
            self.assertFalse((self.directory/'staged').exists())

    def test_rollback_schema_mismatch_and_untrusted_target(self):
        import tarfile, io
        (self.root/'current/manifest.json').write_text(json.dumps({'version':'v1.1.0','schema':15}))
        def download(args):
            output=Path(args[args.index('--output')+1])
            output.mkdir()
            with tarfile.open(output/'codearts2api-panel-v1.0.0-linux-amd64.tar.gz','w:gz') as out:
                data=b'{"version":"v1.0.0","schema":14}'
                info=tarfile.TarInfo('manifest.json')
                info.size=len(data)
                out.addfile(info,io.BytesIO(data))
        with patch.object(web.platform,'machine',return_value='x86_64'),patch.object(web,'run_command',side_effect=download):
            self.assertEqual(self.request('rollback','../x')['error'],'invalid')
            self.request('rollback','v1.0.0')
            state=self.request('status')
            self.assertEqual(state['phase'],'failed')
            self.assertIn('数据格式不兼容',state['message'])
            self.assertFalse((self.directory/'staged').exists())
