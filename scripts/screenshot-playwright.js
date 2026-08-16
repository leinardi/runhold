/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

/**
 * screenshot-playwright.js
 *
 * Captures screenshots of the Runhold console UI kit and preview spec cards
 * using the Playwright Node.js API, which supports clicking nav items to
 * navigate between views (the CLI cannot do this).
 *
 * Called by scripts/screenshot-ui-kit.sh — not intended to be run directly.
 *
 * Args: <dsDir> <outDir> <baseUrl>
 */

"use strict";

const { chromium } = require("playwright");
const fs = require("fs");
const path = require("path");

async function main() {
  const [, , dsDir, outDir, baseUrl] = process.argv;

  if (!dsDir || !outDir || !baseUrl) {
    console.error("Usage: node screenshot-playwright.js <dsDir> <outDir> <baseUrl>");
    process.exit(1);
  }

  const consoleOut = path.join(outDir, "console");
  const previewOut = path.join(outDir, "preview");
  fs.mkdirSync(consoleOut, { recursive: true });
  fs.mkdirSync(previewOut, { recursive: true });

  const executablePath = process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE || undefined;
  const browser = await chromium.launch({ executablePath });
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });

  // -------------------------------------------------------------------------
  // Console screens — load the app once, then click each nav item.
  // -------------------------------------------------------------------------
  const screens = [
    { name: "dashboard",    nav: "Dashboard"   },
    { name: "workloads",    nav: "Workloads"   },
    { name: "containers",   nav: "Containers"  },
    { name: "nodes",        nav: "Nodes"       },
    { name: "resources",    nav: "Resources"   },
    { name: "maintenance",  nav: "Maintenance" },
    { name: "activity",     nav: "Activity"    },
    { name: "settings",     nav: "Settings"    },
  ];

  console.log("Capturing console screens...");
  await page.goto(`${baseUrl}/ui_kits/console/index.html`);

  // Wait for React to mount and the loading skeleton to clear.
  // The app sets loading=false after a short delay; wait for a nav-item to be active.
  await page.waitForSelector(".nav-item", { timeout: 10000 });
  await page.waitForTimeout(2000); // let fonts + icons finish loading

  for (const screen of screens) {
    if (screen.name !== "dashboard") {
      // Click the sidebar button whose text matches the nav label.
      // Shell.jsx renders: <button class="nav-item ...">  <Icon/> Label </button>
      await page.click(`.nav-item:has-text("${screen.nav}")`);
      await page.waitForTimeout(400);
    }
    const outPath = path.join(consoleOut, `${screen.name}.png`);
    await page.screenshot({ path: outPath });
    console.log(`  → ${screen.name}.png`);
  }

  // -------------------------------------------------------------------------
  // Preview spec cards — each is a self-contained component spec HTML file.
  // Content is typically small; resize the viewport to match the actual body
  // height so the screenshot has no blank space below the component.
  // -------------------------------------------------------------------------
  console.log("Capturing preview cards...");
  const previewFiles = fs.readdirSync(path.join(dsDir, "preview"))
    .filter((f) => f.endsWith(".html"))
    .sort();

  // Preview cards are component specs, not full-page UI — 900px wide is enough.
  const PREVIEW_WIDTH = 900;

  for (const file of previewFiles) {
    const name = file.replace(".html", "");

    // Reset to a tall viewport so content can render fully before measurement.
    await page.setViewportSize({ width: PREVIEW_WIDTH, height: 2000 });
    await page.goto(`${baseUrl}/preview/${file}`);
    await page.waitForTimeout(1500);

    // Measure the actual rendered height of the body (content + padding).
    // card.css sets padding: 22px 24px but no height constraint, so
    // getBoundingClientRect().bottom == actual content bottom.
    const contentHeight = await page.evaluate(
      () => Math.ceil(document.body.getBoundingClientRect().bottom)
    );

    // Resize viewport to content dimensions — no blank space below.
    await page.setViewportSize({
      width: PREVIEW_WIDTH,
      height: Math.max(contentHeight, 80),
    });

    const outPath = path.join(previewOut, `${name}.png`);
    await page.screenshot({ path: outPath });
    console.log(`  → ${name}.png`);
  }

  await browser.close();
  console.log("\nScreenshots written to:", outDir);
}

main().catch((err) => {
  console.error("Screenshot failed:", err.message);
  process.exit(1);
});
