import { build } from 'esbuild';

await build({
  entryPoints: ['web/app.ts'],
  bundle: true,
  minify: true,
  outdir: 'web/dist',
  target: 'es2022',
});
