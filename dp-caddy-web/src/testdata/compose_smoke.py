"""Exercise the shipped Compose service in a new project, without touching the install."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
import uuid


parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--context', required=True, help='Docker context to test')
parser.add_argument('--image', help='Use this already-loaded image instead of building from source')
args = parser.parse_args()
project = 'caddy-web-test-' + uuid.uuid4().hex
image = args.image or project + ':local'
docker = ['docker', '--context', args.context]
source = Path(__file__).resolve().parents[2] / 'docker-compose.yaml'
domain = 'compose.example.test'
marker = 'compose-upstream-' + uuid.uuid4().hex
ui = 'http://127.0.0.1:8080'

with tempfile.TemporaryDirectory() as tmp:
    override = Path(tmp) / 'compose.yaml'
    # No published ports or external volumes; the upstream uses the same runtime image.
    override.write_text('''services:
  server:
    image: ${QA_IMAGE:?}
    pull_policy: never
    ports: !reset []
  origin:
    image: ${QA_IMAGE:?}
    pull_policy: never
    entrypoint: [/bin/sh, -ec]
    command: ['mkdir -p /tmp/site; printf %s "$${QA_MARKER}" >/tmp/site/index.html; exec caddy file-server --listen :8000 --root /tmp/site']
    environment:
      QA_MARKER: ${QA_MARKER:?}
''')
    compose = docker + ['compose', '-p', project, '-f', str(source), '-f', str(override)]
    env = dict(os.environ, QA_IMAGE=image, QA_MARKER=marker)

    def run(*cmd, capture=False):
        return subprocess.run(compose + list(cmd), env=env, check=True, text=True,
                              stdout=subprocess.PIPE if capture else None).stdout

    def get(url, *options):
        return run('exec', '-T', 'server', 'wget', '-Y', 'off', '-T', '4', '-qO-',
                   *options, url, capture=True)

    def read_state():
        return json.loads(get(ui + '/api/state', '--header', 'X-DP-Proxy: 1'))

    def check(value, message):
        if not value:
            raise RuntimeError(message)

    built = started = False
    try:
        if not args.image:
            run('build', 'server')
            built = True
        started = True  # up can fail after creating a network, volume or one service.
        run('up', '--wait', '--wait-timeout', '90', '--no-build', '--pull', 'never')
        state = read_state()
        check(state['list'] == [], 'test did not start with an empty volume')
        check('Caddy Web' in get(ui + '/'), 'missing management UI')
        check(len(get(ui + '/material.js')) > 10000, 'missing bundled Material Web')
        payload = {'action': 'save', 'revision': state['revision'], 'record': {
            'name': 'smoke', 'domain': domain, 'upstream': 'http://origin:8000', 'tls': 'http',
            'waf': 'off', 'enable': True}}
        get(ui + '/api/site', '--header', 'X-DP-Proxy: 1', '--header',
            'Content-Type: application/json', '--post-data', json.dumps(payload))
        check(get('http://127.0.0.1/', '--header', 'Host: ' + domain) == marker,
              'proxy did not return the upstream response')
        run('up', '--wait', '--wait-timeout', '90', '--no-build', '--pull', 'never', '--force-recreate', '--no-deps', 'server')
        check([item['site']['domain'] for item in read_state()['list']] == [domain],
              'site did not survive container replacement')
        check(get('http://127.0.0.1/', '--header', 'Host: ' + domain) == marker,
              'proxy did not recover after container replacement')
    finally:
        if started:
            run('down', '--volumes')
        if built:
            subprocess.run(docker + ['image', 'rm', image], check=True)
print('PASS: Compose UI, proxy response and persistent route after container replacement')
