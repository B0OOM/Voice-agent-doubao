import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [vue(), tailwindcss()],
  server: {
    proxy: {
      '/api': {
        target: process.env.VITE_BACKEND_PROXY ?? 'http://localhost:18091',
        changeOrigin: true,
      },
    },
  },
  test: {
    environment: 'jsdom',
  },
})
