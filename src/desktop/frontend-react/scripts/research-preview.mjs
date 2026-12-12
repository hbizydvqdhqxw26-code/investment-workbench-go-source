// 开发验证入口：只读调用已有 CLI。此桥不进入正式桌面 bundle，也不新增生产服务。
import {execFile} from 'node:child_process'
import {promisify} from 'node:util'
import {fileURLToPath} from 'node:url'
import {resolve} from 'node:path'
import {createServer} from 'vite'
const run = promisify(execFile)
const root = fileURLToPath(new URL('../', import.meta.url))
const output = resolve(root, '../../../output')
const executable = process.env.RESEARCH_DATA_EXE || resolve(output, 'candidate/guanlan-data.exe')
const snapshotConfig = process.env.WB_SNAPSHOT_CONFIG || resolve(output, 'desktop/snapshot-link.json')
const server = await createServer({
  root, configFile: resolve(root, 'vite.config.ts'),
  server: {host: '127.0.0.1', port: Number(process.env.RESEARCH_PREVIEW_PORT || 5196), strictPort: true},
  plugins: [{
    name: 'research-cli-preview',
    configureServer(server) {
      server.middlewares.use('/__research/historical-snapshot', async (req, res) => {
        const controller = new AbortController()
        res.on('close', () => {if (!res.writableEnded) controller.abort()})
        const reply = (status, data) => {
          if (res.destroyed) return
          res.statusCode = status; res.setHeader('Content-Type', 'application/json; charset=utf-8')
          res.setHeader('Cache-Control', 'no-store'); res.end(JSON.stringify(data))
        }
        try {
          if (req.method !== 'GET') return reply(405, {error: '仅支持只读查询'})
          const p = new URL(req.url, 'http://127.0.0.1').searchParams
          const action = p.get('action')
          if (!['coverage', 'compare', 'compare-members'].includes(action)) return reply(400, {error: '不支持的查询'})
          const args = ['historical-snapshot', '--action', action]
          if (action !== 'coverage') {
            for (const key of ['date', 'to_date']) {
              const v = p.get(key)
              if (!/^\d{4}-\d{2}-\d{2}$/.test(v || '')) return reply(400, {error: '日期格式不正确'})
              args.push('--' + key.replace('_', '-'), v)
            }
            const time = p.get('time')
            if (!/^\d{2}:\d{2}(:\d{2})?$/.test(time || '')) return reply(400, {error: '缺少快照时刻'})
            args.push('--time', time)
            const mode = p.get('comparison_mode') || 'snapshot_pair'
            if (!['snapshot_pair', 'adjacent'].includes(mode)) return reply(400, {error: '比较模式不正确'})
            args.push('--comparison-mode', mode)
          }
          if (action === 'compare-members') {
            args.push('--limit', '25')
            const transition = p.get('transition')
            if (transition) {
              if (!/^(up|down|flat|unknown),(up|down|flat|unknown)$/.test(transition)) return reply(400, {error: '成员条件不正确'})
              args.push('--transition', transition)
            }
            const cursor = p.get('cursor')
            if (cursor) {
              if (cursor.length > 1024) return reply(400, {error: '分页标记过长'})
              args.push('--cursor', cursor)
            }
          }
          // execFile 参数数组，无 shell；路径来自仓库位置，不接受浏览器传入可执行程序或文件路径。
          const {stdout} = await run(executable, args, {
            cwd: resolve(root, '..'), env: {...process.env, WB_SNAPSHOT_CONFIG: snapshotConfig},
            windowsHide: true, timeout: 60000,
            maxBuffer: 4 * 1024 * 1024, encoding: 'utf8', signal: controller.signal,
          })
          reply(200, JSON.parse(stdout.replace(/^\uFEFF/, '')))
        } catch (error) {reply(502, {error: String(error.message)})}
      })
    },
  }],
})
await server.listen()
console.log('真实 CLI 验证页：http://127.0.0.1:' + server.config.server.port + '/research-preview.html')
