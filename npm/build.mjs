// Generates the npm packages for a release from GoReleaser's binaries:
//
//   <out>/cli-<platform>-<arch>/  one package per binary, limited by `os`/`cpu`
//   <out>/cli/                    @dev-smili/cli, the launcher that depends on them
//
// Usage (run from the repo root, after `goreleaser release` or `goreleaser build`):
//   node npm/build.mjs --version 1.2.3 [--dist dist] [--out dist/npm]

import {
  chmodSync,
  copyFileSync,
  mkdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from 'node:fs'
import { createRequire } from 'node:module'
import { join, resolve } from 'node:path'
import { parseArgs } from 'node:util'

const require = createRequire(import.meta.url)
const { PLATFORMS, binaryName } = require('./smili.js')

const GOOS = { darwin: 'darwin', linux: 'linux', windows: 'win32' }
const GOARCH = { amd64: 'x64', arm64: 'arm64' }

const root = resolve(import.meta.dirname, '..')

const { values: args } = parseArgs({
  options: {
    version: { type: 'string' },
    dist: { type: 'string', default: 'dist' },
    out: { type: 'string', default: 'dist/npm' },
  },
})

const version = args.version?.replace(/^v/, '')
if (!version) {
  console.error('Missing --version.')
  process.exit(1)
}

const launcher = JSON.parse(readFileSync(join(root, 'npm/package.json'), 'utf8'))
const binaries = findBinaries(args.dist)
const out = resolve(args.out)
rmSync(out, { recursive: true, force: true })

for (const [target, name] of Object.entries(PLATFORMS)) {
  const [os, cpu] = target.split('-')
  const binary = binaries.get(target)
  if (!binary) {
    console.error(`GoReleaser did not build a binary for ${target}.`)
    process.exit(1)
  }

  const dir = join(out, `cli-${target}`)
  const file = binaryName(os)
  mkdirSync(dir, { recursive: true })
  copyFileSync(binary, join(dir, file))
  chmodSync(join(dir, file), 0o755)
  copyFileSync(join(root, 'LICENSE'), join(dir, 'LICENSE'))
  writeFileSync(
    join(dir, 'README.md'),
    `# ${name}\n\nThe ${target} binary for [@dev-smili/cli](https://www.npmjs.com/package/@dev-smili/cli). ` +
      'Install that package instead of this one.\n',
  )
  writeJson(join(dir, 'package.json'), {
    name,
    version,
    description: `The ${target} binary for @dev-smili/cli`,
    license: launcher.license,
    repository: launcher.repository,
    os: [os],
    cpu: [cpu],
    files: [file, 'README.md', 'LICENSE'],
    publishConfig: launcher.publishConfig,
  })
  console.log(`Built ${name}@${version}`)
}

const dir = join(out, 'cli')
mkdirSync(dir, { recursive: true })
copyFileSync(join(root, 'npm/smili.js'), join(dir, 'smili.js'))
chmodSync(join(dir, 'smili.js'), 0o755)
copyFileSync(join(root, 'README.md'), join(dir, 'README.md'))
copyFileSync(join(root, 'LICENSE'), join(dir, 'LICENSE'))
writeJson(join(dir, 'package.json'), {
  ...launcher,
  version,
  optionalDependencies: Object.fromEntries(
    Object.values(PLATFORMS).map((name) => [name, version]),
  ),
})
console.log(`Built ${launcher.name}@${version}`)

/** Map each Node `platform-arch` to the path of GoReleaser's binary for it. */
function findBinaries(distDir) {
  const artifacts = JSON.parse(readFileSync(join(distDir, 'artifacts.json'), 'utf8'))
  const found = new Map()
  for (const a of artifacts) {
    const os = GOOS[a.goos]
    const cpu = GOARCH[a.goarch]
    if (a.type === 'Binary' && os && cpu) {
      found.set(`${os}-${cpu}`, resolve(a.path))
    }
  }
  return found
}

function writeJson(path, value) {
  writeFileSync(path, `${JSON.stringify(value, null, 2)}\n`)
}
