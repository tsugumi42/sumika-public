// 调 sumika-dev（native/bin/sumika-dev.exe，Go 写的开发工具，规格-脚本迁Go）。程序不在或是 0 字节就先编一次：
// 用 native/bin/.sumika-dev-build.lock 排他锁串行化首次构建与 version 自重编预热，改名时若别的进程已抢先放好则删掉临时文件并复用现成程序。
// 已经在的由程序自己核对源码摘要、改过就重编。钩子环境里不认的几个变量（不重编、防重编循环、改指别的树）不往下传。
import { closeSync, existsSync, mkdirSync, openSync, readFileSync, renameSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'

// SUMIKA_SCAN_DATA 能把隐私扫描的名单改指到别的目录，只给测试用：带进生产调用会读到编造的或空的名单然后放行，所以默认也删掉；SUMIKA_SCAN_MAIBOT 同理（能把 MaiBot 那份名单改指别处）
const DROP = ['SUMIKA_DEV_NO_REBUILD', 'SUMIKA_DEV_REEXEC_DONE', 'SUMIKA_DEV_ROOT', 'SUMIKA_SCAN_DATA', 'SUMIKA_SCAN_MAIBOT']

const BUILD_LOCK_WAIT_MS = 180_000
const BUILD_LOCK_STALE_MS = 180_000

function hasExe(p: string): boolean {
  try {
    return statSync(p).size > 0
  } catch {
    return false
  }
}

function statMtime(p: string): number | undefined {
  try {
    return statSync(p).mtimeMs
  } catch {
    return undefined
  }
}

function pidAlive(pid: number): boolean {
  try {
    process.kill(pid, 0)
    return true
  } catch (e) {
    return (e as NodeJS.ErrnoException).code === 'EPERM'
  }
}

function acquireBuildLock(lockPath: string, waitMs = BUILD_LOCK_WAIT_MS, staleMs = BUILD_LOCK_STALE_MS): () => void {
  mkdirSync(dirname(lockPath), { recursive: true })
  const end = Date.now() + waitMs
  let permRetries = 0
  for (;;) {
    try {
      const fd = openSync(lockPath, 'wx')
      try {
        writeFileSync(fd, JSON.stringify({ pid: process.pid, at: new Date().toISOString() }))
      } catch (werr) {
        try { closeSync(fd) } catch {}
        try { rmSync(lockPath, { force: true }) } catch {}
        throw werr
      }
      closeSync(fd)
      return () => {
        try { rmSync(lockPath, { force: true }) } catch {}
      }
    } catch (e) {
      const code = (e as NodeJS.ErrnoException).code
      if (code === 'EPERM' || code === 'EACCES') {
        if (++permRetries <= 50 && Date.now() < end) {
          Bun.sleepSync(20)
          continue
        }
        throw e
      }
      if (code !== 'EEXIST') throw e
      let stale = false
      try {
        const o = JSON.parse(readFileSync(lockPath, 'utf8')) as { pid?: unknown }
        const mtime = statMtime(lockPath)
        stale = (typeof o.pid === 'number' && o.pid > 0 && !pidAlive(o.pid)) || (mtime !== undefined && Date.now() - mtime > staleMs)
      } catch {
        const mtime = statMtime(lockPath)
        stale = mtime !== undefined && Date.now() - mtime > 2000
      }
      if (stale) {
        try { rmSync(lockPath, { force: true }) } catch {}
        continue
      }
      if (Date.now() >= end) throw new Error(`等待 sumika-dev 首次编译锁超时（${Math.round(waitMs / 1000)} 秒）：${lockPath}`)
      Bun.sleepSync(25)
    }
  }
}

/** 原子替换编译产物；Windows 并发改名遇 EPERM/EACCES 且目标程序已就绪时删临时文件并复用现成程序。 */
export function installBuiltExe(tmp: string, exe: string, rename: (from: string, to: string) => void = renameSync): void {
  try {
    rename(tmp, exe)
  } catch (err) {
    try { rmSync(tmp, { force: true }) } catch {}
    if (!hasExe(exe)) throw err
  }
}

export function devExe(root: string): string {
  const exe = join(root, 'native/bin/sumika-dev.exe')
  const lock = join(root, 'native/bin/.sumika-dev-build.lock')
  if (hasExe(exe) && !existsSync(lock)) return exe
  const release = acquireBuildLock(lock)
  try {
    if (hasExe(exe)) return exe
    const tmp = `${exe}.new.${process.pid}.${Date.now()}`
    const p = Bun.spawnSync(['go', 'build', '-trimpath=false', '-o', tmp, './cmd/sumika-dev'], { cwd: join(root, 'native'), stdout: 'inherit', stderr: 'inherit' })
    if (p.exitCode !== 0) {
      try { rmSync(tmp, { force: true }) } catch {}
      throw new Error(`sumika-dev 编不过（退出码 ${p.exitCode}），不放行`)
    }
    installBuiltExe(tmp, exe)
    // 首次 go build 编出的程序不带源码摘要，放锁前顺手跑一次 version 让 selfbuild 完成带摘要重编，
    // 避免多个并发测试进程在首次自替换窗口读到未预热产物或撞 EPERM/ENOENT
    const v = Bun.spawnSync([exe, 'version'], { env: devEnv(), stdout: 'pipe', stderr: 'pipe' })
    if (v.exitCode !== 0) throw new Error(`sumika-dev 预热失败（退出码 ${v.exitCode}）：${v.stderr.toString()}`)
    return exe
  } finally {
    release()
  }
}

/** 调 sumika-dev 用的环境变量：从 base 里删掉钩子环境里不认的几个变量。Windows 的环境变量名不分大小写，所以按大写比较所有键（小写的 sumika_scan_data 也删）。
 *  没有“把名单指到别处”的选项了：程序只在测试构建里认 SUMIKA_SCAN_DATA，生产构建见到它直接拒绝（红）；脚本测试要编造的名单，用 makeFakeScanRoot 造一个假仓库根。 */
export function devEnv(base: Record<string, string | undefined> = process.env): Record<string, string | undefined> {
  const env: Record<string, string | undefined> = { ...base }
  for (const k of Object.keys(env)) if (DROP.includes(k.toUpperCase())) delete env[k]
  return env
}
