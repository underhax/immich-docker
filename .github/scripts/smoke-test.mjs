import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

const errors = [];

const check = (label, fn) => {
  try {
    fn();
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    errors.push(`${label}: ${message}`);
  }
};

const checkAsync = async (label, fn) => {
  try {
    await fn();
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    errors.push(`${label}: ${message}`);
  }
};

const assertNonEmptyFile = (filePath) => {
  const stat = fs.statSync(filePath);
  if (!stat.isFile() || stat.size === 0) {
    throw new Error(`Expected non-empty regular file at ${filePath}`);
  }
};

const requiredFiles = [
  '/etc/ssl/certs/ca-certificates.crt',
  '/usr/lib/ssl/cert.pem',
  '/etc/ld.so.cache',
  '/etc/nsswitch.conf',
  '/etc/ImageMagick/policy.xml',
  '/build/build-lock.json',
  '/build/node-version',
  '/build/geodata/ne_10m_admin_0_countries.geojson',
  '/build/www/index.html',
  '/usr/src/app/server/dist/main.js',
];

for (const filePath of requiredFiles) {
  check(`required:${filePath}`, () => assertNonEmptyFile(filePath));
}

const forbiddenPaths = [
  '/bin/sh',
  '/bin/bash',
  '/usr/bin/sh',
  '/usr/bin/bash',
  '/usr/bin/curl',
  '/usr/local/bin/restic',
  '/usr/local/bin/restic-proxy',
  '/etc/passwd',
  '/etc/group',
];

for (const forbidden of forbiddenPaths) {
  check(`forbidden:${forbidden}`, () => {
    if (fs.existsSync(forbidden)) {
      throw new Error(`Forbidden path still exists: ${forbidden}`);
    }
  });
}

check('imagemagick:policy', () => {
  const policy = fs.readFileSync('/etc/ImageMagick/policy.xml', 'utf8');
  for (const pattern of ['MSL', 'PDF']) {
    if (!policy.includes(`pattern="${pattern}"`)) {
      throw new Error(`Missing ImageMagick deny policy for ${pattern}`);
    }
  }
});

check('build-lock:versions', () => {
  const lock = JSON.parse(fs.readFileSync('/build/build-lock.json', 'utf8'));
  const entries = [...(lock.sources || []), ...(lock.packages || [])];
  for (const name of ['ffmpeg', 'imagemagick', 'libvips']) {
    const item = entries.find((entry) => entry?.name === name);
    if (!item?.version) {
      throw new Error(`Missing version entry for ${name} in build-lock.json`);
    }
  }
});

check('build:node-version', () => {
  const version = fs.readFileSync('/build/node-version', 'utf8').trim();
  const expected = process.version.replace(/^v/, '');
  if (version !== expected) {
    throw new Error(`Expected node version ${expected}, got ${version}`);
  }
});

await checkAsync('native-core', async () => {
  const nativeCore = await import('@immich/native-core');
  if (!nativeCore.version() || !nativeCore.vipsVersion()) {
    throw new Error('native-core returned empty version metadata');
  }
});

await checkAsync('exiftool', async () => {
  const { exiftool } = await import('exiftool-vendored');
  try {
    const ver = await exiftool.version();
    if (!ver) {
      throw new Error('exiftool.version() returned empty string');
    }
  } finally {
    await exiftool.end();
  }
});

for (const [bin, args] of [
  ['/usr/bin/ffmpeg', ['-version']],
  ['/usr/bin/ffprobe', ['-version']],
  ['/usr/bin/gzip', ['--version']],
]) {
  check(`exec:${bin}`, () => {
    execFileSync(bin, args, { stdio: 'ignore' });
  });
}

if (fs.existsSync('/usr/bin/pigz')) {
  check('exec:/usr/bin/pigz', () => {
    execFileSync('/usr/bin/pigz', ['--version'], { stdio: 'ignore' });
  });
}

check('postgres-client', () => {
  const pgBase = '/usr/lib/postgresql';
  const versions = fs.readdirSync(pgBase).filter((entry) => {
    return fs.existsSync(path.join(pgBase, entry, 'bin'));
  });
  if (versions.length === 0) {
    throw new Error('No PostgreSQL client versions found in /usr/lib/postgresql');
  }
  for (const ver of versions) {
    for (const tool of ['pg_dump', 'pg_dumpall', 'psql']) {
      execFileSync(path.join(pgBase, ver, 'bin', tool), ['--version'], { stdio: 'ignore' });
    }
  }
});

check('timezone:UTC', () => {
  const formatted = new Intl.DateTimeFormat('en-US', { timeZone: 'UTC' }).format(new Date(0));
  if (!formatted) {
    throw new Error('Intl.DateTimeFormat returned empty output');
  }
});

check('mimalloc:preload', () => {
  const multiarch = process.arch === 'arm64' ? 'aarch64-linux-gnu' : 'x86_64-linux-gnu';
  const mimallocPath = `/usr/lib/${multiarch}/libmimalloc.so.3`;
  assertNonEmptyFile(mimallocPath);
  execFileSync('/usr/local/bin/node', ['-e', 'process.exit(0)'], {
    env: { ...process.env, LD_PRELOAD: mimallocPath, MIMALLOC_PURGE_DELAY: '0' },
    stdio: 'ignore',
  });
});

if (errors.length > 0) {
  process.stderr.write(`${errors.join('\n')}\n`);
  process.exit(1);
}

process.stdout.write('SMOKE_OK\n');
