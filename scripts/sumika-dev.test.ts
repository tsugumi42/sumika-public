// scripts/lib/sumika-dev.ts 和 lefthook.yml 里 pre-commit 那一行（现在钩子只有这一项，隐私扫描是它里面每次都跑的一项）：环境里带着 SUMIKA_SCAN_DATA（能把名单改指到别的目录，只给测试用）时，
// 生产路径不被改道，仍读“真实位置”的名单。真实位置在这里是一个编造的临时仓库：它带一份和真程序一模一样的源码和程序（摘要对得上，不会重编），
// 名单里只有一个编造号码；SUMIKA_SCAN_DATA 指向一个没有名单的空目录，被改道的话扫描会读到空名单、退出 2 或放行，而不是拦下。
import { Database } from 'bun:sqlite'
import { afterAll, beforeAll, expect, setDefaultTimeout, test } from 'bun:test'
import { copyFileSync, cpSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { devEnv, devExe, installBuiltExe } from './lib/sumika-dev.ts'

// --parallel=8 下同时起 sh、git、sumika-dev 偶尔超过默认 5 秒，放宽防超时上限（不放宽任何断言）
setDefaultTimeout(30_000)

const repoRoot = join(import.meta.dir, '..')
const dirs: string[] = []
afterAll(() => { for (const d of dirs) rmSync(d, { recursive: true, force: true }) })
const tmp = () => { const d = mkdtempSync(join(tmpdir(), 'sumika-dev-test-')); dirs.push(d); return d }
const FAKE_NUMBER = '8642097531' // 编的

const cleanEnv = (extra: Record<string, string> = {}): Record<string, string> => {
  const env: Record<string, string> = {}
  for (const [k, v] of Object.entries(process.env)) if (v !== undefined && !k.startsWith('GIT_')) env[k] = v
  return { ...env, ...extra }
}

let fake = ''
let emptyData = ''

beforeAll(() => {
  // 先让真程序编到最新（正常路径，第一次可能要重编，慢）
  const real = devExe(repoRoot)
  const v = Bun.spawnSync([real, 'version'], { env: devEnv(), stdout: 'pipe', stderr: 'pipe' })
  if (v.exitCode !== 0) throw new Error(`sumika-dev 起不来：${v.stderr.toString()}`)
  // 假仓库：同样的源码（SourceDirs 加 go.mod、go.sum）和同一个程序，摘要对得上
  fake = tmp()
  mkdirSync(join(fake, 'native/bin'), { recursive: true })
  for (const f of ['go.mod', 'go.sum']) copyFileSync(join(repoRoot, 'native', f), join(fake, 'native', f))
  for (const d of ['cmd/sumika-dev', 'internal/devtools', 'internal/jsjson', 'internal/netsafe'])
    cpSync(join(repoRoot, 'native', d), join(fake, 'native', d), { recursive: true })
  copyFileSync(real, join(fake, 'native/bin/sumika-dev.exe'))
  // 编造的“真实位置”：名单里一个编造号码
  mkdirSync(join(fake, 'data/dev/human-replies'), { recursive: true })
  writeFileSync(join(fake, 'data/dev/human-replies/groups.json'), JSON.stringify({ g: FAKE_NUMBER }))
  // 聊天库缺了程序就拒绝扫描（退出 2），所以放一个只有表头的空库
  mkdirSync(join(fake, 'data/go/chat'), { recursive: true })
  const db = new Database(join(fake, 'data/go/chat/qq.db'))
  db.run('CREATE TABLE events(actor_kind TEXT, actor_id TEXT, conversation TEXT)')
  db.run('CREATE TABLE qq_people(uid TEXT)')
  db.run('CREATE TABLE qq_groups(gid TEXT, name TEXT)')
  db.close()
  writeFileSync(join(fake, '.gitignore'), 'data/\nnative/\n')
  writeFileSync(join(fake, 'a.md'), `号 ${FAKE_NUMBER}\n`)
  const git = (...a: string[]) => {
    const p = Bun.spawnSync(['git', ...a], { cwd: fake, env: cleanEnv(), stdout: 'pipe', stderr: 'pipe' })
    if (p.exitCode !== 0) throw new Error(`git ${a.join(' ')} 失败：${p.stderr.toString()}`)
  }
  git('init', '-q')
  git('add', '.gitignore', 'a.md')
  emptyData = tmp() // 没有任何名单的空目录：被 SUMIKA_SCAN_DATA 改道到这里，扫描读不到号码
}, 300_000)

// lefthook.yml 里 pre-commit 的那一行（run: 后面双引号里的整行 sh，调 sumika-dev hook pre-commit）
function hookLine(): string {
  const yml = readFileSync(join(repoRoot, 'lefthook.yml'), 'utf8')
  const m = /\npre-commit:\r?\n {2}commands:\r?\n {4}检查:\r?\n(?: {6}#[^\n]*\n)*? {6}run: "([^\n]*)"\r?\n/.exec(yml)
  if (!m) throw new Error('lefthook.yml 里找不到 pre-commit 那一行')
  return m[1]!
}
const runSh = (line: string, env: Record<string, string>) => {
  const p = Bun.spawnSync(['sh', '-c', line], { cwd: fake, env, stdout: 'pipe', stderr: 'pipe' })
  return { code: p.exitCode ?? -1, out: p.stdout.toString() + p.stderr.toString() }
}
const polluted = () => cleanEnv({ SUMIKA_SCAN_DATA: emptyData, SUMIKA_DEV_NO_REBUILD: '1', SUMIKA_DEV_ROOT: join(emptyData, 'nowhere') })

test('钩子那一行清掉环境里的 SUMIKA_SCAN_DATA：仍读真实位置的名单，拦下编造号码', () => {
  const r = runSh(hookLine(), polluted())
  expect(r.code).toBe(1)
  expect(r.out).toContain('拦 号码')
  expect(r.out).not.toContain(FAKE_NUMBER)
  expect(r.out).not.toContain('SUMIKA_SCAN_DATA')
})

test('改坏检查：钩子那一行不清它，生产程序见到它就拒绝扫描（红），不读编造的名单（这个测试能看出漏清）', () => {
  const r = runSh(hookLine().replace(' -u SUMIKA_SCAN_DATA', ''), polluted())
  expect(r.code).toBe(1) // hook 把每项的红汇总成 1；隐私扫描自己的 2 在输出里看（拒绝扫描）
  expect(r.out).toContain('拒绝扫描')
  expect(r.out).not.toContain('拦 号码')
})

test('小写名的变量也改不了名单：要么被清掉照常拦，要么程序拒绝（红），绝不放行', () => {
  const env = { ...polluted() }
  delete (env as Record<string, string>).SUMIKA_SCAN_DATA
  env.sumika_scan_data = emptyData
  env.sumika_scan_maibot = join(emptyData, 'x.db')
  const r = runSh(hookLine(), env)
  expect(r.code).toBe(1)
  expect(r.out.includes('拦 号码') || r.out.includes('拒绝扫描')).toBe(true)
  expect(r.out).not.toContain('没发现')
})

test('sumika-dev.ts 的生产路径默认删掉 SUMIKA_SCAN_DATA（大小写不论）：仍读真实位置的名单', () => {
  const lower = devEnv({ ...cleanEnv(), sumika_scan_data: emptyData, Sumika_Scan_Maibot: emptyData })
  expect(Object.keys(lower).some((k) => k.toUpperCase().startsWith('SUMIKA_SCAN_'))).toBe(false)
  const env = devEnv({ ...cleanEnv(), SUMIKA_SCAN_DATA: emptyData })
  expect(env.SUMIKA_SCAN_DATA).toBeUndefined()
  const spawnEnv = Object.fromEntries(Object.entries(env).filter(([, v]) => v !== undefined)) as Record<string, string>
  const p = Bun.spawnSync([devExe(fake), 'check', 'private', '--staged'], { cwd: fake, env: spawnEnv, stdout: 'pipe', stderr: 'pipe' })
  const out = p.stdout.toString() + p.stderr.toString()
  expect(p.exitCode).toBe(1)
  expect(out).toContain('拦 号码')
  expect(out).not.toContain('SUMIKA_SCAN_DATA')
})

test('生产构建的程序见到 SUMIKA_SCAN_DATA、SUMIKA_SCAN_MAIBOT（含小写名）就拒绝扫描，退出码 2', () => {
  // 小写名只在 Windows 上和大写是同一个变量（环境变量名不分大小写）；Linux 上它是另一个变量、程序读不到，照常拿真实名单扫描拦下（退出码 1），
  // 那一边“绝不放行”由上面“小写名的变量也改不了名单”那条管（2026-11-19 公开仓库 CI 的 Linux 一格）
  const extras: Record<string, string>[] = [{ SUMIKA_SCAN_DATA: emptyData }, { SUMIKA_SCAN_MAIBOT: emptyData }]
  if (process.platform === 'win32') extras.push({ sumika_scan_data: emptyData })
  for (const extra of extras) {
    const p = Bun.spawnSync([devExe(fake), 'check', 'private', '--staged'], { cwd: fake, env: cleanEnv(extra), stdout: 'pipe', stderr: 'pipe' })
    const out = p.stdout.toString() + p.stderr.toString()
    expect(p.exitCode).toBe(2)
    expect(out).toContain('拒绝扫描')
  }
})

test('devExe 并发冷启动与改名冲突兜底：排他锁回收陈旧锁、多进程并发无 EPERM/ENOENT，目标已存在时改名失败删临时文件复用', async () => {
  // 1) installBuiltExe 兜底分支：目标已存在时改名抛 EPERM -> 删临时文件并复用；目标不存在或 0 字节 -> 删临时文件并抛错
  const d = tmp()
  const existingExe = join(d, 'sumika-dev.exe')
  const tmpOk = `${existingExe}.new.1`
  writeFileSync(existingExe, 'existing-binary')
  writeFileSync(tmpOk, 'fresh-binary')
  const eperm = Object.assign(new Error('EPERM: operation not permitted'), { code: 'EPERM' })
  installBuiltExe(tmpOk, existingExe, () => { throw eperm })
  expect(existsSync(tmpOk)).toBe(false)
  expect(readFileSync(existingExe, 'utf8')).toBe('existing-binary')

  const missingExe = join(d, 'missing.exe')
  const tmpFail = `${missingExe}.new.2`
  writeFileSync(tmpFail, 'fresh-binary')
  expect(() => installBuiltExe(tmpFail, missingExe, () => { throw eperm })).toThrow('EPERM')
  expect(existsSync(tmpFail)).toBe(false)

  // 2) 干净目录 + 陈旧锁（已退出 PID）下 3 进程并发调 devExe：全部成功，无锁与临时文件残留
  const cold = tmp()
  mkdirSync(join(cold, 'native/bin'), { recursive: true })
  for (const f of ['go.mod', 'go.sum']) copyFileSync(join(repoRoot, 'native', f), join(cold, 'native', f))
  for (const sub of ['cmd/sumika-dev', 'internal/devtools', 'internal/jsjson', 'internal/netsafe'])
    cpSync(join(repoRoot, 'native', sub), join(cold, 'native', sub), { recursive: true })
  const dead = Bun.spawn([process.execPath, '-e', ''], { stdout: 'ignore', stderr: 'ignore' })
  await dead.exited
  writeFileSync(join(cold, 'native/bin/.sumika-dev-build.lock'), JSON.stringify({ pid: dead.pid, at: new Date().toISOString() }))

  const modUrl = pathToFileURL(join(repoRoot, 'scripts/lib/sumika-dev.ts')).href
  const script = `import { devExe, devEnv } from ${JSON.stringify(modUrl)}; const exe = devExe(${JSON.stringify(cold)}); const v = Bun.spawnSync([exe, 'version'], { env: devEnv(), stdout: 'pipe', stderr: 'pipe' }); if (v.exitCode !== 0) { console.error(v.stderr.toString()); process.exit(v.exitCode ?? 1) }; console.log(exe)`
  const procs = Array.from({ length: 3 }, () => Bun.spawn([process.execPath, '-e', script], { cwd: repoRoot, env: cleanEnv(), stdout: 'pipe', stderr: 'pipe' }))
  const results = await Promise.all(procs.map(async (p) => ({
    code: await p.exited,
    out: await new Response(p.stdout).text(),
    err: await new Response(p.stderr).text(),
  })))
  for (const r of results) {
    if (r.code !== 0) throw new Error(`并发 devExe 失败（exit ${r.code}）：${r.err}`)
    expect(r.out.trim()).toBe(join(cold, 'native/bin/sumika-dev.exe'))
  }
  expect(statSync(join(cold, 'native/bin/sumika-dev.exe')).size).toBeGreaterThan(0)
  const leftover = readdirSync(join(cold, 'native/bin')).filter((f) => f.includes('.new.') || f === '.sumika-dev-build.lock')
  expect(leftover).toEqual([])
}, 120_000)
