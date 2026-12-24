"""Small Linux host adapter, shipped with the CLI; run via python3 -I."""
import base64
import fcntl
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import shutil
from string import Template
import subprocess as sp
import sys
import tarfile
import tempfile
import time
import urllib.request
import uuid
import zipfile


def require(condition, message):
    if not condition:
        raise ValueError(message)


def run(*args, stdin=None, timeout=1800):
    result = sp.run(args, input=stdin, capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        raise RuntimeError(f'{args[0]} failed: {result.stderr.strip()[-600:]}')
    return result.stdout.strip()


def compose(*args):
    return run('docker', 'compose', '-f', 'compose.yaml', *args)


def restic(*args):
    return run('restic', '--json', *args, timeout=7200)


def managed_disk():
    if not cfg['vm']:
        return
    require(os.path.ismount('/srv/lazyminecraft'), 'data disk not mounted')
    req = urllib.request.Request('http://169.254.169.254/metadata/instance/compute?api-version=2021-02-01', headers={'Metadata': 'true'})
    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=5) as response:
        vm = json.load(response)
    require(vm['resourceId'].lower() == cfg['vm'].lower(), 'SSH host does not match Azure VM')
    os.environ['AZURE_ACCOUNT_NAME'] = cfg['storage']


def setup_repo():
    password = Path(s['PasswordFile'])
    require(password.is_file() and not password.stat().st_mode & 0o077, 'supply a private restic password file (0600)')
    if not cfg['vm'] and not Path(s['Repo']).exists():
        restic('init')
    elif cfg['vm']:
        probe = sp.run(['restic', 'cat', 'config'], capture_output=True)
        if probe.returncode == 10:  # repository does not exist
            restic('init')
    restic('cat', 'config')


def render(private):
    rootless = 'rootless' in run('docker', 'info', '--format', '{{json .SecurityOptions}}')
    env = dict(EULA='TRUE', VERSION=s['Version'], LEVEL_NAME=s['World'], ONLINE_MODE='true',
               UID=str(0 if rootless else os.getuid()), GID=str(0 if rootless else os.getgid()))
    if bedrock:
        image = 'itzg/minecraft-bedrock-server@sha256:0b9601c0c543b0e47a7fb830c1a385eb6287bac7c6bc655ac239417e89841c02'
        env.update(ALLOW_LIST='true', ENABLE_SSH='TRUE')
        file = Path('data/allowlist.json')
        if not file.exists():
            require(not Path('initialized').exists(), 'missing allowlist; refusing to reset access')
            file.write_text(json.dumps([{'name': n.strip(), 'ignoresPlayerLimit': False} for n in s['Players'].split(',')]))
        read_allowlist()
        port = '19132:19132/udp'
        console = 'ssh: game:2222\n      passwordFile: /server/.remote-console.yaml'
    else:
        image = 'itzg/minecraft-server@sha256:2fe790e54fc0138ab9f011b38473c11161984b911d32ebfd6877f7411f736937'
        env.update(TYPE='FABRIC' if s['Fabric'] else 'VANILLA', LEVEL=s['World'], MEMORY='4G',
                   ENABLE_RCON='TRUE', ENABLE_WHITELIST='TRUE', WHITELIST=s['Players'])
        port = '25565:25565/tcp'
        console = 'rcon: game:25575\n      passwordFile: /server/.rcon-cli.yaml'
    if s['Port']:
        port = str(s['Port']) + ':' + port.split(':')[1]
    ports = [] if private else [('' if cfg['ssh'] else '127.0.0.1:') + port]
    if bedrock and tuple(map(int, s['Version'].split('.'))) >= (1, 26, 50):
        external = str(s['Port'] or 19132)
        bind = '' if cfg['ssh'] else '127.0.0.1:'
        ports = [] if private else [bind + external + ':19132/tcp', bind + external + ':19132/udp']
        env['SERVER_UDP_PORTS'] = external + ':19132'
        ip = s['PublicIP'] or '127.0.0.1'
        if cfg['vm']:
            req = urllib.request.Request('http://169.254.169.254/metadata/instance/network/interface/0/ipv4/ipAddress/0/publicIpAddress?api-version=2021-02-01&format=text', headers={'Metadata':'true'})
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req,timeout=5) as response:
                ip = response.read().decode().strip()
            if not ip:
                req = urllib.request.Request('http://169.254.169.254/metadata/loadbalancer?api-version=2020-10-01', headers={'Metadata':'true'})
                with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=5) as response:
                    frontend = json.load(response)['loadbalancer']['publicIpAddresses']
                require(len(frontend) == 1, 'expected a single Azure public address')
                ip = frontend[0]['frontendIpAddress']
            require(ipaddress.IPv4Address(ip).is_global, 'invalid Azure public address')
        elif cfg['ssh']:
            require(s['PublicIP'], 'configure public_ip on this SSH Bedrock server')
        env['SERVER_PUBLIC_IP'] = ip
    text = Template(cfg['compose']).substitute(ID=key, IMAGE=image, ENV=json.dumps(env),
        PORTS=json.dumps(ports))
    Path('compose.yaml').write_text(text)
    Path('backup.yml').write_text(Template(cfg['backup']).substitute(EDITION=s['Edition'], CONSOLE=console, WORLD=world.relative_to('data')))
    compose('config', '--quiet')


def valid(folder):
    return (folder / 'level.dat').is_file() and (folder / ('db' if bedrock else 'region')).is_dir()


def players():
    out = compose('exec', '-T', 'game', 'mc-monitor', *(['status-bedrock','-host','127.0.0.1'] if bedrock else ['status', '-show-player-count']))
    if not bedrock:
        return int(out)
    m = re.search(r'\bonline=(\d+)', out) or re.search(r'(\d+)\s*/\s*\d+', out)
    if not m:
        raise ValueError('cannot determine Bedrock player count: ' + out)
    return int(m[1])


def boot(private):
    require(s['Accept'], 'accept the Minecraft EULA first')
    require(valid(world) or not Path('initialized').exists(), 'managed world missing; refusing regeneration')
    setup_repo()
    render(private)
    compose('up', '-d', '--wait', '--wait-timeout', '420', 'game')
    # NetherNet answers the health probe before the initial world save.
    for _ in range(90):
        if valid(world):
            break
        time.sleep(1)
    require(valid(world), 'expected world not found after startup')
    Path('initialized').touch()
    if private:
        shutdown()
        print('Isolated boot succeeded; review world and settings before start.')
        return
    compose('up', '-d', 'backup')
    Path('publisher.py').write_text(cfg['script'])
    Path('publish.json').write_text(json.dumps({**cfg, 'action': 'publish', 'script': ''}))
    schedule()
    print('Game healthy. Backup service started; check status for a completed snapshot.')


def schedule():
    service = 'lmc-' + key
    units = Path.home() / '.config/systemd/user'
    units.mkdir(mode=0o700, parents=True, exist_ok=True)
    for ext, content in [('service', f'[Service]\nType=oneshot\nWorkingDirectory={Path.cwd()}\nExecStart=/usr/bin/python3 -I publisher.py\n'),
                         ('timer', f'[Timer]\nOnActiveSec=2min\nOnUnitActiveSec=5min\nUnit={service}.service\n[Install]\nWantedBy=timers.target\n')]:
        dest = units / (service + '.' + ext)
        require(not dest.exists() or dest.read_text() == content, f'conflicting systemd unit: {dest}')
        dest.write_text(content)
    run('systemctl', '--user', 'daemon-reload')
    run('systemctl', '--user', 'enable', '--now', service + '.timer')
    if run('loginctl', 'show-user', str(os.getuid()), '-p', 'Linger', '--value') != 'yes':
        print('WARNING: enable loginctl enable-linger for this account to publish after logout')


def shutdown():
    cid = compose('ps', '-aq', 'game')
    require(cid, 'no game container; cannot attest clean stop')
    if compose('ps', '-q', 'game'):
        require(players() == 0, 'players online; leave the game before stopping')
    compose('stop', 'game')
    compose('stop', 'backup')
    state = json.loads(run('docker', 'inspect', '--format', '{{json .State}}', cid))
    require(state['Status'] == 'exited' and state['ExitCode'] == 0 and not state['OOMKilled'], 'game did not exit cleanly; inspect before retry')


def snapshot(paths, kind):
    marker = dict(server=key, edition=s['Edition'], version=s['Version'], fabric=s['Fabric'], world=str(world), kind=kind, nonce=uuid.uuid4().hex)
    Path('manifest.json').write_text(json.dumps(marker))
    lines = restic('backup', '--tag', key, '--tag', kind, 'manifest.json', *map(str, paths))
    summary = json.loads(lines.splitlines()[-1])
    snap = summary['snapshot_id']
    require(re.fullmatch('[0-9a-f]{64}', snap), 'missing full snapshot ID')
    actual = json.loads(restic('dump', snap, '/manifest.json'))
    require(actual == marker, 'remote snapshot receipt did not match this run')
    Path('remote.json').write_text(json.dumps(dict(time=time.time(), snapshot=snap, kind=kind)))
    return snap


def extras():
    paths = []
    for name in ('allowlist.json', 'whitelist.json', 'ops.json', 'permissions.json', 'mods', 'config', 'behavior_packs', 'resource_packs', 'banned-ips.json', 'banned-players.json'):
        p = Path('data') / name
        if p.exists():
            paths.append(p)
    # Do not copy generated console credentials into a portable backup.
    props = Path('data/server.properties')
    if props.exists():
        Path('settings.properties').write_text(''.join(line for line in props.read_text().splitlines(True) if not re.match(r'\s*(rcon\.password|management-server-secret)\s*[:=]', line)))
        paths.append(Path('settings.properties'))
    return paths


def publish():
    files = sorted(Path('archives').glob('*.mcworld' if bedrock else '*.zip'), key=lambda p: p.stat().st_mtime, reverse=True)
    if not files or files[0].stat().st_mtime > time.time() - 30:
        return
    newest = files[0]
    if Path('published').exists() and Path('published').read_text() == newest.name:
        return
    with zipfile.ZipFile(newest) as archive:
        require(archive.testzip() is None and any(Path(n).name == 'level.dat' for n in archive.namelist()), 'incomplete archive')
    snap = snapshot([newest, *extras()], 'archive')
    restic('forget', '--tag', key, '--group-by', 'tags', '--keep-hourly', '24', '--keep-daily', '14', '--keep-weekly', '4', '--prune')
    Path('published').write_text(newest.name)
    for old in files[2:]:
        old.unlink(missing_ok=True)
    print(snap)


def restore(verify_only=False):
    snap = cfg['snapshot']
    require(re.fullmatch('[0-9a-f]{64}', snap), 'full snapshot ID required')
    with tempfile.TemporaryDirectory(dir='.') as tmp:
        restic('restore', snap, '--verify', '--target', tmp)
        manifests = list(Path(tmp).rglob('manifest.json'))
        base = [p.parent for p in manifests if (p.parent / world).is_dir()]
        require(len(base) == 1, 'expected one full snapshot (not a live archive)')
        root = base[0]
        m = json.loads((root / 'manifest.json').read_text())
        require((m['server'], m['edition'], m['version'], m['world'], m['fabric'], m['kind']) ==
                (cfg['from'], s['Edition'], s['Version'], str(world), s['Fabric'], 'full'), 'snapshot identity mismatch')
        require(valid(root / world) and not any(p.is_symlink() for p in root.rglob('*')), 'invalid restored layout')
        require(hashlib.sha256((root / world / 'level.dat').read_bytes()).hexdigest() == (root / 'level.sha256').read_text(), 'level checksum mismatch')
        if verify_only:
            print('Verified full snapshot, manifest, restored data and level checksum in temporary storage.')
            return
        if (root / 'settings.properties').exists():
            (root / 'settings.properties').rename(root / 'data/server.properties')
        (root / 'data').rename('data')


def ingest():
    with tempfile.TemporaryDirectory(dir='.') as tmp:
        with tarfile.open(fileobj=sys.stdin.buffer, mode='r|') as tar:
            for entry in tar:
                require(entry.isfile() or entry.isdir(), 'not a regular file')
                tar.extract(entry, tmp, filter='data')
        complete = Path(tmp) / '.lmc-transfer-complete'
        require(complete.is_file() and valid(Path(tmp)), 'incomplete world import')
        complete.unlink()
        world.parent.mkdir(parents=True, exist_ok=True)
        Path(tmp).rename(world)


def read_allowlist():
    entries = json.loads(Path('data/allowlist.json').read_text())
    names = [item['name'] for item in entries]
    require(names and all(isinstance(n, str) and n.strip() for n in names), 'empty or invalid allowlist')
    return names


def console(command):
    uid = compose('exec', '-T', 'game', 'stat', '-c', '%u:%g', '/data')
    require(re.fullmatch(r'[0-9]+:[0-9]+', uid), 'cannot resolve server user')
    compose('exec', '-T', '--user', uid, 'game', 'send-command', command)


def parse_roster(text):
    text = re.sub(r'\x1b\[[0-9;]*m|§.', '', text)
    matches = list(re.finditer(r'There are (\d+)(?:/| of a max of | of a max | of | out of )(\d+) players online:[ \t]*(?:\r?\n)?([^\r\n]*)', text, re.I))
    if not matches:
        return None
    count, capacity, line = matches[-1].groups()
    line = re.sub(r'^\[[^\]]*INFO\]\s*', '', line)
    names = [name.strip() for name in line.split(',') if name.strip()] if int(count) else []
    if len(names) != int(count) or any(not re.fullmatch(r'[\w #.-]{1,64}', n) for n in names):
        names = None
    return {'online': int(count), 'capacity': int(capacity), 'names': names}


def roster():
    if bedrock:
        # Restrict the response window to this query, not historical joins.
        since = f'{time.time():.6f}'
        console('list')
        result = None
        for _ in range(6):
            time.sleep(0.25)
            result = parse_roster(compose('logs', '--no-log-prefix', '--no-color', '--since', since, '--tail', '60', 'game'))
            if result and result['names'] is not None:
                break
    else:
        result = parse_roster(compose('exec', '-T', 'game', 'rcon-cli', 'list'))
    if not result:
        result = {'online': players(), 'capacity': None, 'names': None}
    print(json.dumps(result))


def allowlist():
    require(bedrock, 'live allowlist requires Bedrock')
    names = read_allowlist()
    if action != 'allowlist list':
        name = cfg['player']
        require(re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9_ ]{0,31}', name) and name == name.strip(), 'invalid Gamertag')
        add = action == 'allowlist add'
        match = next((n for n in names if n.casefold() == name.casefold()), None)
        if add == (match is None):
            require(add or len(names) > 1, 'cannot remove the last player')
            require(compose('ps', '-q', 'game'), 'start the server before editing the live allowlist')
            verb = 'add' if add else 'remove'
            console(f'allowlist {verb} "{match or name}"')
            for _ in range(40):
                time.sleep(0.25)
                try:
                    names = read_allowlist()
                except json.JSONDecodeError:
                    continue
                if any(n.casefold() == name.casefold() for n in names) == add:
                    break
            else:
                raise ValueError('change not confirmed; recheck the list and server logs')
    print(json.dumps(names))


def properties(change=None):
    path = Path('data/server.properties')
    require(path.resolve() == path.absolute() and path.is_file(), 'expected a regular server.properties')
    allowed = {'gamemode', 'force-gamemode', 'difficulty', 'view-distance', 'max-players', 'player-idle-timeout'}
    allowed.update({'tick-distance', 'allow-cheats'} if bedrock else {'simulation-distance'})
    raw = path.read_bytes()
    rows = raw.splitlines(keepends=True)
    selected = {}
    for i, line in enumerate(rows):
        name, sep, val = line.partition(b'=')
        field = name.strip().decode('ascii', errors='replace')
        if sep and field in allowed:
            require(field not in selected, f'duplicate property: {field}')
            selected[field] = (i, val.strip().decode('ascii', errors='replace'))
    if change is None:
        for field, (_, val) in sorted(selected.items()):
            print(f'{field}={val}')
        return
    field, sep, val = change.partition('=')
    require(sep and field in selected and re.fullmatch('[a-z0-9]+', val), 'unknown or missing property')
    i, before = selected[field]
    if before == val:
        print(f'{field} already set on disk; live setting not checked')
        return
    require(path.stat().st_uid == os.getuid(), 'unexpected server.properties owner')
    eol = b'\r\n' if rows[i].endswith(b'\r\n') else b'\n'
    rows[i] = change.encode('ascii') + eol
    with tempfile.NamedTemporaryFile(dir='.', prefix='server.properties.bak-', delete=False) as backup:
        backup.write(raw)
    with tempfile.TemporaryDirectory(dir='data') as folder:
        new = Path(folder) / 'server.properties'
        new.write_bytes(b''.join(rows))
        require(path.read_bytes() == raw, 'server.properties changed during edit; retry')
        new.replace(path)
    print(f'{field}: {before} -> {val}. Restart required. Original: {backup.name}')


def game_command(line):
    require(line and not any(c in line for c in '\r\n\x00') and len(line.encode()) <= 1024, 'expected one command')
    require(compose('ps', '-q', 'game'), 'game is not running')
    if not bedrock:
        answer = compose('exec', '-T', 'game', 'rcon-cli', line)
        print(answer or 'Sent to Java RCON; no output returned.')
        return
    since = f'{time.time():.6f}'
    console(line)
    print('Sent to Bedrock. Recent game logs (not proof of success):')
    time.sleep(0.5)
    print(compose('logs', '--no-log-prefix', '--no-color', '--since', since, '--tail', '16', 'game') or 'No response yet; check logs.')


def world_archive():
    folder = Path('archives')
    require(folder.is_dir() and not folder.is_symlink(), 'missing archive directory')
    ext = '.mcworld' if bedrock else '.zip'
    pattern = re.compile(re.escape(s['World']) + r'\.\d{8}-\d{6}' + re.escape(ext))

    def files():
        return {p for p in folder.iterdir() if pattern.fullmatch(p.name) and not p.is_symlink() and p.is_file()}

    available = files()
    if action == 'backup catalog':
        entries = []
        for path in available:
            if zipfile.is_zipfile(path):
                entries.append(dict(name=path.name, size=path.stat().st_size))
        print(json.dumps(entries))
        return
    if action == 'backup named':
        path = folder / cfg['archive']
        require(path in available, 'archive rotated; refresh the list')
        available = {path}
    if action == 'backup stream':
        path = folder / cfg['archive']
        require(path in available, 'archive rotated; retry the download')
        with path.open('rb') as src:
            shutil.copyfileobj(src, sys.stdout.buffer, 1024 * 1024)
        return
    fresh = action == 'backup fresh'
    if fresh:
        require(not Path('retired').exists() and not Path('paused').exists(), 'game is stopped')
        compose('exec', '-T', 'backup', '/opt/bedrock/bedrockifier-tool', 'trigger-backup', '--config-folder', '/config')
    deadline = time.monotonic() + 180
    while True:
        choices = files() - available if fresh else available
        if choices:
            path = max(choices, key=lambda p: p.stat().st_mtime_ns)
            try:
                with zipfile.ZipFile(path) as archive:
                    require(any(Path(n).name == 'level.dat' for n in archive.namelist()), 'not a world archive')
                break
            except zipfile.BadZipFile:
                if not fresh:
                    raise ValueError('latest archive incomplete or corrupt; retry later')
        require(fresh, 'no local world archives; start the game and try --fresh')
        require(time.monotonic() < deadline, 'new archive not ready; check backup logs')
        time.sleep(1)
    with path.open('rb') as src:
        digest = hashlib.file_digest(src, 'sha256').hexdigest()
    print(json.dumps(dict(name=path.name, sha256=digest, size=path.stat().st_size)))


def main():
    managed_disk()
    os.environ.update(RESTIC_PASSWORD_FILE=s['PasswordFile'], RESTIC_REPOSITORY=s['Repo'])
    dest = Path(s['Dir'])
    require(dest.resolve() == dest, 'refusing redirected path')
    if action in ('preflight','restore'):
        os.environ['RESTIC_REPOSITORY'] = cfg['sourceRepo']
        if cfg['sourceStorage']:
            os.environ['AZURE_ACCOUNT_NAME'] = cfg['sourceStorage']
    if action == 'preflight':
        require(not dest.exists(), 'destination must not exist')
        require(os.access(dest.parent, os.W_OK), 'parent directory not writable')
        restic('cat', 'config')
        return
    if cfg.get('requireNew'):
        require(action in ('restore', 'import') and not dest.exists(), 'restore destination must not exist')
        dest.mkdir(mode=0o700)
        (dest / 'owner.json').write_text(json.dumps([key, s]))
    elif not dest.exists():
        if action == 'status':
            print('Not deployed')
            return
        require(action in ('deploy','import','restore'), 'not deployed')
        dest.mkdir(mode=0o700)
        (dest / 'owner.json').write_text(json.dumps([key, s]))
    os.chdir(dest)
    owner, settings = json.loads(Path('owner.json').read_text())
    settings.setdefault('PublicIP', '')
    require(owner == key and settings == s, 'unmanaged directory or configuration drift; use a new target')
    if action == 'logs':
        service, lines = cfg['service'], cfg['lines']
        require(service in ('game', 'backup') and 0 <= lines <= 5000, 'invalid log parameters')
        args = ['docker','compose','-f','compose.yaml','logs','--no-color','--no-log-prefix','--tail',str(lines)]
        if cfg['follow']:
            args.append('--follow')
        os.execvp('docker', [*args, service])
    if action == 'players':
        return roster()
    if action != 'status':
        lock = open('owner.json', 'r')
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    if action == 'backup snapshot':
        snap = cfg['snapshot']
        require(re.fullmatch('[0-9a-f]{64}', snap), 'expected full snapshot ID')
        marker = json.loads(restic('dump', snap, '/manifest.json'))
        require((marker['server'], marker['world'], marker['edition'], marker['kind']) ==
                (key, str(world), s['Edition'], 'archive'), 'wrong server, world or snapshot type')
        name = cfg['archive']
        require(Path(name).name == name and name.endswith('.mcworld' if bedrock else '.zip'), 'invalid archive name')
        os.execvp('restic', ['restic', 'dump', snap, '/archives/' + name])
    if action in ('backup inspect full', 'backup verify full'):
        snap = cfg['snapshot']
        require(re.fullmatch('[0-9a-f]{64}', snap), 'expected full snapshot ID')
        marker = json.loads(restic('dump', snap, '/manifest.json'))
        require(marker['server'] == key and marker['kind'] == 'full', 'wrong server or snapshot type')
        if action == 'backup inspect full':
            print(json.dumps({k: marker[k] for k in ['server', 'edition', 'version', 'fabric', 'world', 'kind']}))
            return
        cfg['from'] = key
        return restore(verify_only=True)
    if action in ('backup catalog', 'backup named', 'backup latest', 'backup fresh', 'backup stream'):
        return world_archive()
    if action == 'config show':
        return properties()
    if action in ('config set', 'command'):
        require(not Path('retired').exists(), 'source is retired')
        if action == 'config set':
            return properties(cfg['admin'])
        return game_command(cfg['admin'])
    if action in ('allowlist list','allowlist add','allowlist remove'):
        return allowlist()
    if action == 'publish':
        if Path('paused').exists():
            return
        return publish()
    if action == 'status':
        if Path('compose.yaml').exists():
            print(compose('ps', '-a', '--format', '{{.Service}}: {{.Status}}'))
            if compose('ps', '-q', 'game'):
                print('Players:', players())
        print('Free GiB:', shutil.disk_usage('.').free // 2**30)
        last = max((p.stat().st_mtime for p in Path('archives').glob('*')), default=None)
        print('Last local:', time.ctime(last) if last else 'none')
        if Path('remote.json').is_file():
            receipt = json.loads(Path('remote.json').read_text())
            print('Last verified:', time.ctime(receipt['time']), receipt['kind'], receipt['snapshot'])
        else:
            print('Last verified: none')
        for name in ['failure', 'retired', 'pending']:
            if Path(name).exists():
                print(name, Path(name).read_text())
        return
    if action == 'backup list':
        print(restic('snapshots', '--tag', key))
        return
    if action in ('stop', 'retire'):
        shutdown()
        require(valid(world), 'world missing')
        Path('level.sha256').write_text(hashlib.sha256((world / 'level.dat').read_bytes()).hexdigest())
        snap = snapshot([world, 'level.sha256', *extras()], 'full')
        Path('paused').touch()
        if action == 'retire':
            Path('retired').touch()
        print(snap)
        return
    require(not Path('retired').exists(), 'migration source retired; see rollback instructions')
    require(s['Accept'], 'EULA not accepted')
    if action in ('import','restore'):
        require(not Path('data').exists() and not Path('initialized').exists(), 'restore/import only into an empty target')
        if action == 'restore':
            restore()
            os.environ['RESTIC_REPOSITORY'] = s['Repo']
            os.environ['AZURE_ACCOUNT_NAME'] = cfg['storage']
        else:
            ingest()
        Path('pending').touch()
    for folder in ['data', 'archives', 'backup-config']:
        Path(folder).mkdir(exist_ok=True)
    if Path('pending').exists():
        require(valid(world), 'incomplete import')
        boot(True)
        Path('pending').unlink()
        return
    Path('paused').unlink(missing_ok=True)
    boot(False)


if __name__ == '__main__':
    os.umask(0o077)
    if len(sys.argv) > 1:
        cfg = json.loads(base64.b64decode(sys.argv[1]))
    else:
        cfg = json.loads(Path('publish.json').read_text())
    s, key, action = cfg['server'], cfg['id'], cfg['action']
    s.setdefault('PublicIP', '')
    bedrock = s['Edition'] == 'bedrock'
    world = Path('data/worlds' if bedrock else 'data') / s['World']
    try:
        main()
        if action == 'publish':
            Path('failure').unlink(missing_ok=True)
    except Exception as exc:
        if action == 'publish':
            Path('failure').write_text(str(exc))
        sys.exit(str(exc))
