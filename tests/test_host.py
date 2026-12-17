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

    def test_probe(self):
        for value in ['online=2 max=10', 'Players 2/10']:
            with patch.object(host, 'compose', return_value=value):
                self.assertEqual(host.players(), 2)
        with patch.object(host, 'compose', return_value='unknown'):
            self.assertRaises(ValueError, host.players)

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
            host.restore()
            self.assertEqual((host.world / 'db/entry').read_bytes(), b'payload')
            host.restic('check')
