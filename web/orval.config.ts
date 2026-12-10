import { defineConfig } from 'orval';

export default defineConfig({
  web: {
    input: './.openapi.gen.yaml',
    output: {
      mode: 'single',
      target: './src/api/client.gen.ts',
      client: 'fetch',
      // Off by default; user path params are free text such as `@some name`.
      urlEncodeParameters: true,
      override: {
        fetch: { includeHttpResponseReturnType: false },
        mutator: { path: './src/api/http.ts', name: 'apiFetch' },
      },
    },
  },
});
