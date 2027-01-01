import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// Для `npm run dev`: те же правила, что в nginx.conf.
export default defineConfig({
  plugins: [react()],
  // Не вставлять мелкие файлы в CSS как data: их запрещает Content-Security-Policy в nginx.conf.
  build: { assetsInlineLimit: 0 },
  server: {
    port: 8080,
    proxy: {
      '/api/auth': 'http://localhost:8081',
      '/api/products': 'http://localhost:8082',
      '/api/reviews': 'http://localhost:8082',
      '/api/orders': 'http://localhost:8082',
      '/api/cart': 'http://localhost:8082',
      '/api/gift-boxes': 'http://localhost:8082',
      '/api/payments': 'http://localhost:8083',
      '/api/deliveries': { target: 'http://localhost:8085', ws: true },
      '/api/admin/deliveries': 'http://localhost:8085',
      '^/api/admin/(orders|products|promo-codes)': 'http://localhost:8082',
      '/api/admin/payments': 'http://localhost:8083',
      '/api/admin/letters': 'http://localhost:8084',
      '/api/admin/reconciliations': 'http://localhost:8083',
    },
  },
})
