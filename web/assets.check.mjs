import { readFile } from 'node:fs/promises';
import assert from 'node:assert/strict';

// The logo and the vendored 霞鹜文楷, which the hosted website and the
// desktop client (ui/) both use.
const logo = await readFile(new URL('./assets/brand-logo.png', import.meta.url));
assert.equal(logo.subarray(0, 8).toString('hex'), '89504e470d0a1a0a', 'brand asset must be a genuine PNG');
assert.equal(logo[24], 8, 'brand asset should use standard 8-bit channels');
assert.ok([4, 6].includes(logo[25]), 'brand asset must carry an alpha channel, not a baked-in white background');
assert.equal(logo[28], 0, 'brand asset should use non-interlaced PNG encoding');
// 霞鹜文楷 is self-hosted and sliced by unicode-range, so a browser downloads
// only the subsets a page actually needs.
for (const weight of ['regular', 'bold']) {
  const face = await readFile(new URL(`./fonts/lxgw-wenkai/lxgwwenkai-${weight}.css`, import.meta.url), 'utf8');
  assert.match(face, /font-family:\s*'LXGW WenKai'/);
  assert.match(face, /unicode-range:/, 'vendored font CSS must keep its unicode-range slicing');
  assert.equal(/https?:\/\/|@import/.test(face), false, 'vendored font CSS must not reach a CDN');
  const slices = [...face.matchAll(/url\('\.\/(files\/[^']+\.woff2)'\)/g)];
  assert.ok(slices.length > 20, `expected many ${weight} subsets, found ${slices.length}`);
  const first = await readFile(new URL(`./fonts/lxgw-wenkai/${slices[0][1]}`, import.meta.url));
  assert.equal(first.subarray(0, 4).toString('latin1'), 'wOF2', 'vendored subset must be a real woff2');
}
const ofl = await readFile(new URL('./fonts/lxgw-wenkai/OFL.txt', import.meta.url), 'utf8');
assert.match(ofl, /SIL OPEN FONT LICENSE/i, 'the vendored font must ship its licence');
