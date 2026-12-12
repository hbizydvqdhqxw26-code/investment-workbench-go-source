import {defineConfig} from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import {devMarketPlugin} from './devMarketPlugin'

// 浏览器里（npm run dev）没有 Wails 运行时，core/backend.ts 自动改用 mock 后端；
// 样板间切到「真实实时行情」时走 devMarketPlugin 的只读本地行情代理。
export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    devMarketPlugin(),
    {
      name: 'component-workbench-entry',
      apply: 'serve',
      configureServer(server) {
        server.middlewares.use((req, res, next) => {
          if (req.method !== 'GET' && req.method !== 'HEAD') return next()

          const url = new URL(req.url ?? '/', 'http://localhost')
          if ((url.pathname !== '/' && url.pathname !== '/index.html') || url.searchParams.get('wb_sample') !== '1') {
            return next()
          }

          url.searchParams.delete('wb_sample')
          res.writeHead(302, {Location: `/component-workbench.html${url.search}`}).end()
        })
      },
    },
  ],
  server: {host: '127.0.0.1', port: 5180},
  build: {outDir: 'dist', emptyOutDir: true},
})
