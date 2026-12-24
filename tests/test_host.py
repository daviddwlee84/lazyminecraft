"""Exercise the embedded adapter with temporary data only."""
import io
import importlib.util
import os
from pathlib import Path
import shutil
import tarfile
import tempfile
import unittest
from unittest.mock import patch


source = Path(__file__).resolve().parents[1] / 'templates/backup/host.py'
spec = importlib.util.spec_from_file_location('adapter', source)
host = importlib.util.module_from_spec(spec)
spec.loader.exec_module(host)


class AdapterTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.addCleanup(os.chdir, os.getcwd())
        os.chdir(folder.name)
        host.key = 'demo'
        host.s = dict(Version='1.26.71.1', Edition='bedrock', Fabric=False)
        host.world = Path('data/worlds/demo')
        host.bedrock = True

    def test_allowlist(self):
        Path('data').mkdir()
        file = Path('data/allowlist.json')
        file.write_text('[{"name":"First"}]')
        with patch.object(host, 'cfg', {'player':'First'}, create=True), patch.object(host, 'action', 'allowlist remove', create=True), patch.object(host, 'compose') as docker:
            self.assertRaisesRegex(ValueError, 'last player', host.allowlist)
            host.cfg['player'] = 'name"\nstop'
            self.assertRaisesRegex(ValueError, 'invalid', host.allowlist)
            docker.assert_not_called()
            host.action = 'allowlist add'
            host.cfg['player'] = 'New Player'
            def send(*args):
                if args[0] == 'ps':
                    return 'running'
                if 'stat' in args:
                    return '1000:1000'
                self.assertIn('1000:1000', args)
                self.assertEqual(args[-1], 'allowlist add "New Player"')
                file.write_text('[{"name":"First"},{"name":"New Player"}]')
            docker.side_effect = send
            with patch.object(host.time, 'sleep'), patch('builtins.print'):
                host.allowlist()
                host.allowlist()
            self.assertEqual(docker.call_count, 3)

    def test_roster(self):
        self.assertEqual(host.parse_roster('[INFO] There are 2/10 players online:\nChris, New Player')['names'], ['Chris','New Player'])
        self.assertEqual(host.parse_roster('There are 1 of a max of 20 players online: Alex')['names'], ['Alex'])
        self.assertEqual(host.parse_roster('There are 0/10 players online:\n[INFO] unrelated')['names'], [])
        self.assertIsNone(host.parse_roster('There are 2/10 players online: Alex')['names'])
        self.assertIsNone(host.parse_roster('Server started'))

    def test_config_edit(self):
        Path('data').mkdir()
        path = Path('data/server.properties')
        original = b'# comments\r\nrcon.password=private\r\ndifficulty=easy\r\n'
        path.write_bytes(original)
        with patch('builtins.print') as output:
            host.properties()
            output.assert_called_once_with('difficulty=easy')
            self.assertRaises(ValueError, host.properties, 'rcon.password=test')
            host.properties('difficulty=hard')
        self.assertEqual(path.read_bytes(), original.replace(b'easy', b'hard'))
        backup, = Path('.').glob('server.properties.bak-*')
        self.assertEqual(backup.read_bytes(), original)
        self.assertEqual(backup.stat().st_mode & 0o077, 0)
        path.write_bytes(original + b'difficulty=normal\n')
        self.assertRaises(ValueError, host.properties, 'difficulty=easy')

    def test_command(self):
        with patch.object(host, 'compose', return_value='ok') as docker, patch.object(host, 'console') as console, patch.object(host.time, 'sleep'), patch('builtins.print'):
            self.assertRaises(ValueError, host.game_command, 'list\nstop')
            host.game_command('list')
            console.assert_called_once_with('list')
            host.bedrock = False
            host.game_command('say hello')
            docker.assert_called_with('exec', '-T', 'game', 'rcon-cli', 'say hello')

    def test_probe(self):
        for value in ['online=2 max=10', 'Players 2/10']:
            with patch.object(host, 'compose', return_value=value):
                self.assertEqual(host.players(), 2)
        with patch.object(host, 'compose', return_value='unknown'):
            self.assertRaises(ValueError, host.players)

    def test_archive_catalog(self):
        import zipfile
        host.s['World'] = 'demo'
        host.cfg = {'archive': 'demo.20261219-123456.mcworld'}
        folder = Path('archives')
        folder.mkdir()
        archive = folder / host.cfg['archive']
        with zipfile.ZipFile(archive, 'w') as z:
            z.writestr('level.dat', b'level')
            z.writestr('db/CURRENT', b'entry')
        (folder / 'demo.20261219-123457.mcworld').write_bytes(b'partial')
        (folder / 'demo.20261219-123458.mcworld').symlink_to(archive.name)
        with patch.object(host, 'action', 'backup catalog', create=True), patch('builtins.print') as output:
            host.world_archive()
            self.assertEqual(host.json.loads(output.call_args.args[0]), [{'name':archive.name,'size':archive.stat().st_size}])
            host.action = 'backup named'
            host.world_archive()
            self.assertEqual(host.json.loads(output.call_args.args[0])['name'], archive.name)
            host.cfg['archive'] = '../other.mcworld'
            self.assertRaises(ValueError, host.world_archive)

    def test_truncated_world(self):
        data = io.BytesIO()
        with tarfile.open(mode='w', fileobj=data) as archive:
            for name in ['level.dat', 'db/example']:
                archive.addfile(tarfile.TarInfo(name))
        data.seek(0)
        with patch.object(host.sys, 'stdin') as stdin:
            stdin.buffer = data
            self.assertRaisesRegex(ValueError, 'incomplete', host.ingest)
        self.assertFalse(host.world.exists())

    @unittest.skipUnless(shutil.which('restic'), 'restic not installed')
    def test_full_round_trip(self):
        repo = str(Path.cwd() / 'repo')
        with patch.dict(os.environ, {'RESTIC_REPOSITORY':repo, 'RESTIC_PASSWORD':os.urandom(32).hex()}):
            host.restic('init')
            (host.world / 'db').mkdir(parents=True)
            (host.world / 'db/entry').write_bytes(b'payload')
            (host.world / 'level.dat').write_bytes(b'level')
            Path('level.sha256').write_text(host.hashlib.sha256(b'level').hexdigest())
            snap = host.snapshot([host.world, 'level.sha256'], 'full')
            Path('data').rename('original')
            host.cfg = {'snapshot':snap, 'from':'wrong'}
            self.assertRaisesRegex(ValueError, 'identity', host.restore)
            host.cfg['from'] = host.key
            host.restore(verify_only=True)
            self.assertFalse(Path('data').exists())
            host.restore()
            self.assertEqual((host.world / 'db/entry').read_bytes(), b'payload')
            host.restic('check')
