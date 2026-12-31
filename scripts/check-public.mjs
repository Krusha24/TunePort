// Check the working tree, including untracked files. Never print matched values.
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { lstatSync, readFileSync, realpathSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const git = (...args) => execFileSync('git', args, { encoding: 'utf8' }).split('\0').filter(Boolean)
const root = realpathSync(fileURLToPath(new URL('../', import.meta.url)))
if (realpathSync(process.cwd()) !== root || realpathSync(git('rev-parse', '--show-toplevel')[0].trim()) !== root) {
  throw new Error('Run from the root of a TunePort Git checkout')
}
const files = git('ls-files', '-z', '--cached', '--others', '--exclude-standard')
if (!['go.mod', 'desktop/main.go', 'desktop/frontend/package.json', 'LICENSE'].every(path => files.includes(path))) {
  throw new Error('Missing required TunePort sources')
}
const ignored = new Set(git('ls-files', '-z', '--cached', '--ignored', '--exclude-standard'))
// Only allow the reviewed demo screenshots, never arbitrary local captures.
const screenshots = new Map([
  ['docs/images/start-ru.png', '7cbaf2ee99de627d7f4acd68a80ffba404f6888a254e4e36a09e44e1c8d2fc5f'],
  ['docs/images/start-en.png', 'c3949acbeb9eef8bc5212581f230faa402b9615c5232594f8296ebb53192a661'],
  ['docs/images/tracks-ru.png', 'ed6dbfa1323d6ab2d48de9eb4e69e2c1732610e73be59361be4840d7a65917f4'],
  ['docs/images/tracks-en.png', '50113fc3f02a3ec2bd5342f04aa8ff1f99d43407c786a416f491aabbd1487473'],
  ['docs/images/review-ru.png', '01b1dfc7ac89b899aa9dac6387e04c6c5353c25c679ea3b71c34863e96c0a742'],
  ['docs/images/review-en.png', 'a5da664d7b7f38ab1a0bac6f5cde916966d7cadf0a38599113b44be222ec0a05'],
])
const rules = {
  'private key': /-----BEGIN [\w ]*PRIVATE KEY-----/,
  'local path': /(?:[A-Za-z]:[\\/]+[Uu]sers[\\/]+|\/(?:home|Users)\/)[^\\/\s]+[\\/]/,
  'token': /\b(?:gh[pousr]_|github_pat_|y0_Ag|AQAAAAA)[\w-]{20,}|\bBearer\s+[A-Za-z0-9._~-]{24,}/i,
  'credential': /(?:access_token|refresh_token|client_?secret|password|client_?id)["']?\s*[:=]\s*["'][\w./+=~-]{20,}["']/i,
  'Spotify application ID': /\b[0-9a-f]{32}\b/i,
}
function flag(file, issue) {
  console.error(`${file}: ${issue}`)
  process.exitCode = 1
}
for (const file of files) {
  if (ignored.has(file)) flag(file, 'tracked despite ignore rules')
  const stat = lstatSync(file)
  if (!stat.isFile() || stat.size > 2 ** 21) {
    flag(file, 'inspect file type or size')
    continue
  }
  if (['desktop/icon.ico', 'desktop/frontend/public/tuneport.png'].includes(file)) continue
  if (screenshots.has(file)) {
    if (createHash('sha256').update(readFileSync(file)).digest('hex') !== screenshots.get(file)) {
      flag(file, 'review changed screenshot for private data')
    }
    continue
  }
  const text = readFileSync(file, 'utf8')
  if (text.includes('\0') || /\.(jsonl|csv|zip|7z|sqlite|data|edits|bin|log)$/i.test(file)) {
    flag(file, 'unexpected binary or data file')
    continue
  }
  for (const [i, line] of text.split('\n').entries()) {
    for (const [name, pattern] of Object.entries(rules)) {
      if (pattern.test(line)) flag(`${file}:${i + 1}`, name)
    }
  }
}
console.log(`Checked ${files.length} working-tree paths (not Git history).`)
