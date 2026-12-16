// Regenerates the README screenshots (docs/screens/*.png) of the xrayGOUI
// web UI. Prerequisites:
//   1. A demo instance with fake profiles, isolated from the real data:
//      .\xraygoui.exe -port 9999 -data-dir testdata\screens-data -no-browser
//      then POST /api/profiles with profile*.json and PUT /api/routing with
//      routing.json from this folder.
//   2. npm install playwright-core   (uses the installed Edge via channel msedge)
// Run: node shots.js
const { chromium } = require('playwright-core');
const fs = require('fs');
const path = require('path');

const BASE = 'http://127.0.0.1:9999';
const OUT = path.join(__dirname, '..', '..', 'docs', 'screens');

async function shootLang(browser, lang) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 1000 }, deviceScaleFactor: 1.5 });
  await ctx.addInitScript((l) => { localStorage.setItem('lang', l); }, lang);
  const page = await ctx.newPage();
  await page.goto(BASE, { waitUntil: 'networkidle' });
  await page.waitForSelector('#profile-list li');

  // Start the first profile so the UI shows the live "running" state.
  await page.evaluate(() => fetch('/api/start/NL-Amsterdam', { method: 'POST' }));
  await page.waitForSelector('#status-dot.running', { timeout: 15000 });

  // Open the VLESS/REALITY profile in the editor.
  await page.click('#profile-list li:has-text("NL-Amsterdam")');
  await page.waitForSelector('#profile-form:not(.hidden)');
  await page.waitForTimeout(600); // let the header poll refresh mixed info
  await page.screenshot({ path: path.join(OUT, `main-${lang}.png`) });
  console.log(`saved main-${lang}.png`);

  // Routing dialog with demo rules.
  await page.click('#btn-routing');
  await page.waitForSelector('#routing-dialog[open]');
  await page.waitForTimeout(400);
  await page.screenshot({ path: path.join(OUT, `routing-${lang}.png`) });
  console.log(`saved routing-${lang}.png`);

  // Stop the runner, close everything.
  await page.evaluate(() => fetch('/api/stop', { method: 'POST' }));
  await ctx.close();
}

(async () => {
  fs.mkdirSync(OUT, { recursive: true });
  const browser = await chromium.launch({ channel: 'msedge', headless: true });
  await shootLang(browser, 'en');
  await shootLang(browser, 'ru');
  await browser.close();
  console.log('done');
})().catch((e) => { console.error(e); process.exit(1); });
