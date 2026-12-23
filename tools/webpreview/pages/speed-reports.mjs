// SPDX-License-Identifier: MIT
//
// Measures Reports (#361), see tools/webpreview/speed.mjs.
import { measure } from "../speed.mjs";

// time chooses another time in the drawer for it.
const time = (choice, name) => ({
  name,
  prepare: async (page) => {
    await page.locator("#time-open").click();
    await page.locator(`input[value="${choice}"]`).first().check({ force: true });
    await page.waitForTimeout(500);
  },
  press: (page) => page.locator('[role="dialog"] button[type="submit"], dialog button[type="submit"]').first(),
});
const twelve = time("months", "to 12 months"), month = time("thisMonth", "to this month");

await measure({
  name: "Reports",
  address: "/reports",
  answer: () => document.querySelectorAll("[data-showpiece] li").length > 2 && document.querySelector("[data-showpiece] h2")?.textContent,
  // Not "this year": in December that is the last 12 months, and the answer would be the same.
  changes: [month, twelve, time("lastYear", "to last year"), twelve, time("all", "to all time"), twelve, month, twelve, time("lastYear", "to last year"), twelve],
});
