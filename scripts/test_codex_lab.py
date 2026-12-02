import importlib.util
from pathlib import Path
import unittest
import json
import tempfile
from unittest.mock import patch, MagicMock

spec = importlib.util.spec_from_file_location('lab', Path(__file__).with_name('codex-lab.py'))
lab = importlib.util.module_from_spec(spec)
spec.loader.exec_module(lab)

class CatalogTests(unittest.TestCase):
    def test_precise_levels_and_model_specific_limits(self):
        def row(name, levels, context):
            return {'id': name, 'client_profile': {'context_window': context,
                'reasoning_control': {'mode': 'validated', 'default_effort': 'medium',
                    'capability': {'controls': {'responses': {'status': 'supported', 'effort_levels': levels}}}}}}
        catalog, skipped = lab.build_catalog([
            row('three', ['low', 'high', 'max'], 16384),
            row('five', ['low', 'medium', 'high', 'xhigh', 'max'], 1048576),
            {'id':'unknown'},
        ])
        three, five = catalog['models']
        self.assertEqual([r['effort'] for r in three['supported_reasoning_levels']], ['low', 'high', 'max'])
        self.assertEqual(three['default_reasoning_level'], 'low')
        self.assertEqual(five['default_reasoning_level'], 'medium')
        self.assertEqual(three['auto_compact_token_limit'], int(16384 * .7))
        self.assertEqual(five['auto_compact_token_limit'], 45000)
        self.assertEqual(skipped[0]['model'], 'unknown')
        self.assertEqual(three['input_modalities'], ['text'])

    def test_refresh_preserves_menu_preferences_and_isolates_state(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root/'home').mkdir()
            config = root/'home/config.toml'
            config.write_text('model = "chosen"\nmodel_reasoning_effort = "high"\n')
            response = MagicMock()
            response.read.return_value = json.dumps({'data':[{'id':'chosen','client_profile':{'context_window':32768}}]}).encode()
            opener = MagicMock()
            opener.open.return_value.__enter__.return_value = response
            with patch.object(lab.urllib.request, 'build_opener', return_value=opener):
                cmd, env, work, count, _ = lab.prepare(root, 'http://127.0.0.1:10087', 'fixture-secret')
            self.assertEqual(config.read_text(), 'model = "chosen"\nmodel_reasoning_effort = "high"\n')
            self.assertEqual(env['CODEX_HOME'], str(root/'home'))
            self.assertEqual(work, root/'workspace')
            self.assertEqual(count, 1)
            self.assertFalse(any(x.startswith(('model_context_window=', 'model_auto_compact_token_limit=')) for x in cmd))
            self.assertNotIn('fixture-secret', ' '.join(cmd))
            self.assertNotIn('fixture-secret', (root/'home/models.json').read_text())

    def test_remote_catalog_is_read_by_codex_and_file_mode_remains_available(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            data = json.dumps({'models':[{'slug':'awsquick-smart'}]}).encode()
            response = MagicMock()
            response.read.return_value = data
            opener = MagicMock()
            opener.open.return_value.__enter__.return_value = response
            base = 'http://127.0.0.1:10087'
            with patch.object(lab.urllib.request, 'build_opener', return_value=opener):
                args, *_ = lab.prepare(root, base, 'fixture')
                self.assertIn('model_providers.codearts_lab.model_catalog_url="' + base + '/v1/models"', args)
                self.assertFalse((root / 'home/models.json').exists())
                self.assertIn('features.api_key_model_discovery=true', args)
                args, *_ = lab.prepare(root, base, 'fixture', mode='file')
                self.assertTrue(any(arg.startswith('model_catalog_json=') for arg in args))
                self.assertTrue((root / 'home/models.json').is_file())

    def test_unverified_levels_are_not_advertised(self):
        c, _ = lab.build_catalog([{'id': 'legacy', 'client_profile': {'context_window':32768,
            'reasoning_control': {'mode':'legacy', 'capability':{'controls':{'responses':{
                'status':'supported','effort_levels':['high']}}}}}}])
        self.assertEqual(c['models'][0]['supported_reasoning_levels'], [])
        self.assertIsNone(c['models'][0]['default_reasoning_level'])

if __name__ == '__main__': unittest.main()
