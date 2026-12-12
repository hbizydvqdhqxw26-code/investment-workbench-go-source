// 逐数量布局原型的独立静态构建：以本目录为 Vite root，导入的共享 src 只参与打包。
// 生产入口（vite.config.ts / Wails）不改；构建命令与产物哈希见 README「冻结」与 MANIFEST-v3.json。
// 产物默认落在 frontend-react/tmp/layout-counts/frozen-dist-v3（tmp 不入库）。
import {dirname, resolve} from 'node:path'
import {fileURLToPath} from 'node:url'
import {defineConfig} from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

const here = dirname(fileURLToPath(import.meta.url))

export default defineConfig({
  root: here,
  base: './',
  plugins: [react(), tailwindcss()],
  build: {
    outDir: resolve(here, '../../tmp/layout-counts/frozen-dist-v3'),
    emptyOutDir: true,
    target: 'es2022',
    sourcemap: false,
  },
})
