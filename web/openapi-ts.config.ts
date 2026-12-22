import { defineConfig } from '@hey-api/openapi-ts'

export default defineConfig({
  input: '../api/openapi.yaml',
  output: 'src/api/gen',
  plugins: [
    '@hey-api/typescript',
    '@hey-api/sdk',
    '@hey-api/client-fetch',
    { name: '@faker-js/faker', compatibilityVersion: 10 },
    { name: 'msw', source: ['@hey-api/examples', '@faker-js/faker'] },
  ],
})
