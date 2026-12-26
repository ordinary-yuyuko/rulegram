/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig(({ mode }) => {
  const mock = mode === 'mock' || mode === 'demo'
  return {
  plugins: [vue()],
  // 构建信息由 Makefile 和 deploy/Dockerfile 以环境变量传入，见 src/buildinfo.ts
  envPrefix: ['VITE_', 'MADOUMAKI_BUILD_'],
  // mockServiceWorker.js 只在 mock 模式下作为静态资源提供，不进生产构建
  publicDir: mock ? 'mock-public' : 'public',
  build: {
    // web/dist/.gitkeep 必须保留，否则 go:embed all:dist 在全新检出时找不到目录
    emptyOutDir: false,
  },
  server: {
    proxy:
      mock
        ? undefined
        : {
            '/api': 'http://127.0.0.1:8080',
            '/healthz': 'http://127.0.0.1:8080',
          },
  },
  test: {
    environment: 'jsdom',
  },
  }
})
