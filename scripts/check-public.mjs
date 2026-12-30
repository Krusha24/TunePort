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
  ['docs/images/start-ru.png', 'df2c703bd304539e4cf99caf42d5f84f94ce69db1e9a2b93c640771a168cd888'],
  ['docs/images/start-en.png', '7f97a85e00292ff3bf84002b7c3f83f6586036cca28f63bdd284f8460acb0f30'],
  ['docs/images/tracks-ru.png', 'd62445d133a5fbf39e889521b64818ec2410ba75faeae0a9b01018c1ea93aa70'],
  ['docs/images/tracks-en.png', 'f7f1e2b68bf4cc835c933258cdee82bc7868e4d8d9d4131641449fc199ec4c9e'],
  ['docs/images/review-ru.png', 'ab3aa8e828f4b6ae565c63156784a4d4e03aee11f2b7dc576a0512066eef254b'],
  ['docs/images/review-en.png', '7c19d7599db5099aa3feab895c47b173b42ef9dc38ee43383f0a998cf2192a26'],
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
