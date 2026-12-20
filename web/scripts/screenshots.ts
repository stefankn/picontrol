// Takes the README's screenshots from the UI with the mock backend, in light
// and dark: `just screenshots`. It needs Google Chrome, and Go for the OLED
// preview.
import { mkdir } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { chromium, type Browser, type Page } from 'playwright-core';
import { createServer } from 'vite';

const root = fileURLToPath(new URL('..', import.meta.url));
const out = fileURLToPath(new URL('../../docs/assets/screenshots/', import.meta.url));

// Wide enough for the whole navigation bar, with room around the content.
const WIDTH = 1440;
const HEIGHT = 900;

type Shot = { name: string; hash: string; height?: number; ready: (page: Page) => Promise<unknown> };
const shots: Shot[] = [
  // Shown on its own in the README, so it can be taller: all charts fit.
  { name: 'status', hash: '#/status', height: 1080, ready: (p) => linesDrawn(p, 7) },
  { name: 'fan', hash: '#/fan', ready: (p) => linesDrawn(p, 2) },
  { name: 'leds', hash: '#/leds', ready: ledsLit },
  { name: 'display', hash: '#/display/edit/home', ready: oledDrawn },
  { name: 'network', hash: '#/network', ready: (p) => p.locator('main table tbody tr').first().waitFor() },
];

/** The charts have drawn at least n lines through the mock's history. */
function linesDrawn(page: Page, n: number) {
  return page.waitForFunction(
    (n) => [...document.querySelectorAll('main path[class*="stroke-"]')].filter((l) => (l.getAttribute('d') ?? '').length > 500).length >= n,
    n,
  );
}

/** The breathing effect is near its brightest. */
function ledsLit(page: Page) {
  return page.waitForFunction(() => {
    const led = document.querySelector('[aria-label="Preview"] > div');
    if (!led) return false;
    const rgb = getComputedStyle(led).backgroundColor.match(/\d+/g)?.map(Number) ?? [];
    return Math.max(...rgb.slice(0, 3)) >= 110;
  }, undefined, { polling: 'raf' });
}

/** The page's elements are listed, and `picontrol render` has drawn it. */
async function oledDrawn(page: Page) {
  await page.locator('main .list-row').first().waitFor();
  await page.waitForFunction(() => {
    const img = document.querySelector<HTMLImageElement>('img[alt="OLED preview"]');
    return !!img && img.complete && img.naturalWidth > 0;
  });
}

// The mock draws its figures from Math.random. A fixed seed (mulberry32)
// makes the charts look alike on every run; this one gives an ordinary hour:
// around 54 °C, the fan switching on and off, CPU below 60 %.
let seed = 808;
Math.random = () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 2 ** 32;
};

/** Playwright's messages go on with pages of browser logs. */
const firstLine = (e: unknown) => (e instanceof Error ? e.message : String(e)).split('\n')[0];

async function launch(): Promise<Browser> {
  try {
    return await chromium.launch({ channel: 'chrome' });
  } catch (e) {
    throw new Error(`Google Chrome did not start (is it installed?): ${firstLine(e)}`);
  }
}

async function main() {
  const server = await createServer({ root, logLevel: 'warn', server: { host: '127.0.0.1', port: 0 } });
  let browser: Browser | undefined;
  let failed = 0;
  try {
    await server.listen();
    const addr = server.httpServer?.address();
    if (!addr || typeof addr === 'string') throw new Error('the dev server has no port');
    browser = await launch();
    await mkdir(out, { recursive: true });

    for (const colorScheme of ['light', 'dark'] as const) {
      const context = await browser.newContext({
        viewport: { width: WIDTH, height: HEIGHT },
        deviceScaleFactor: 2,
        colorScheme,
        locale: 'en-GB',
      });
      // The mock's port list has the tested Pi's own link-local address.
      await context.route('**/api/ports', async (route) => {
        const response = await route.fetch();
        await route.fulfill({ response, body: (await response.text()).replace(/fe80::[0-9a-f:]+/g, 'fe80::1') });
      });
      // No "v9.9.9 available" badge from the mock.
      await context.route('**/api/update', (route) => route.fulfill({ json: { current: 'mock', checked: false, available: false } }));
      for (const shot of shots) {
        const page = await context.newPage();
        const name = `${shot.name}-${colorScheme}.png`;
        page.on('pageerror', (e) => console.error(`${name}: error in the page: ${firstLine(e)}`));
        try {
          await page.setViewportSize({ width: WIDTH, height: shot.height ?? HEIGHT });
          // The first OLED preview waits for a Go build.
          page.setDefaultTimeout(60_000);
          await page.goto(`http://127.0.0.1:${addr.port}/${shot.hash}`);
          await page.locator('header [role="status"][title="live"]').waitFor();
          await shot.ready(page);
          await page.screenshot({ path: out + name });
          console.log(`docs/assets/screenshots/${name}`);
        } catch (e) {
          console.error(`${name}: the screen did not load: ${firstLine(e)}`);
          failed++; // go on with the others
        }
        await page.close();
      }
      await context.close();
    }
  } finally {
    await browser?.close();
    await server.close();
  }
  if (failed) throw new Error(`${failed} not taken`);
}

main().then(
  () => process.exit(0),
  (e) => {
    console.error(`screenshots: ${e instanceof Error ? e.message : e}`);
    process.exit(1);
  },
);
