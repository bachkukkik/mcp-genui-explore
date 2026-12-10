import {defineConfig} from 'vite';
import {viteSingleFile} from 'vite-plugin-singlefile';

// One self-contained HTML file: every script and stylesheet is inlined, so the
// same artifact can be served by `go:embed` at `/` and inside an MCP App
// `ui://` iframe (which cannot load sibling assets).
export default defineConfig({
  plugins: [viteSingleFile()],
  build: {
    target: 'esnext',
    outDir: 'dist',
    cssCodeSplit: false,
    assetsInlineLimit: 100_000_000,
  },
});
