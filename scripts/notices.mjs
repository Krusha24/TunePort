// Run from the repository root after npm ci --prefix desktop/frontend.
import { execFileSync } from 'node:child_process'
import { readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { dirname, join, relative, sep } from 'node:path'

const go = (...args) => execFileSync('go', args, { encoding: 'utf8' }).trim()
const read = file => readFileSync(file, 'utf8').replace(/\r\n/g, '\n').trimEnd()
const docs = new Map()
function collect(name, root, dir = root) {
  const files = readdirSync(dir, { withFileTypes: true })
    .filter(f => f.isFile() && /^(licen[cs]e|notice|copyright|copying)([._-]|$)/i.test(f.name))
  if (!files.length && dir === root) throw Error(`Missing license: ${name}`)
  for (const file of files) {
    const path = join(dir, file.name)
    docs.set(`${name} / ${relative(root, path).split(sep).join('/')}`, read(path))
  }
}

const format = '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}}|{{.Module.Dir}}|{{.Dir}}{{end}}{{end}}'
const packages = go('list', '-deps', '-tags', 'desktop,production', '-f', format, './desktop')
const dirs = new Set()
for (const line of packages.split(/\r?\n/).filter(Boolean)) {
  const [name, root, pkg] = line.split('|')
  if (!root || !pkg || relative(root, pkg).startsWith('..')) throw Error(name)
  for (let dir = pkg; !dirs.has(dir); dir = dirname(dir)) {
    collect(name, root, dir)
    dirs.add(dir)
    if (dir === root) break
  }
}
collect('Go standard library and runtime', go('env', 'GOROOT'))
const frontend = 'desktop/frontend'
const lock = JSON.parse(read(`${frontend}/package-lock.json`))
for (const [path, dep] of Object.entries(lock.packages)) {
  if (!path || dep.dev) continue
  const dir = join(frontend, path)
  const pkg = JSON.parse(read(join(dir, 'package.json')))
  if (pkg.version !== dep.version) throw Error(`Run npm ci: ${path}`)
  collect(`${pkg.name} ${dep.version}`, dir)
}
docs.set('Feather (portions of Lucide) / LICENSE', read('docs/feather-LICENSE.txt'))

const header = `TunePort — Windows x64 desktop build
Third-party notices / Уведомления о сторонних компонентах

Spotify and Yandex Music logos belong to their respective owners.
See desktop/ASSETS.md for sources. Microsoft Edge WebView2 Runtime is a
separate system dependency.

Unmodified MPL-2.0 component source:
https://github.com/hashicorp/golang-lru/tree/v2.0.7
Other dependency versions and checksums: go.mod, go.sum and
desktop/frontend/package-lock.json. Regenerate with node scripts/notices.mjs.
`
const sections = [...docs.keys()].sort().map(key => `--- ${key} ---\n\n${docs.get(key)}\n`)
writeFileSync('THIRD_PARTY_NOTICES.txt', [header, ...sections].join('\n'))
