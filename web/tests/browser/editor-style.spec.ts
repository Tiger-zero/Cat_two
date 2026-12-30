import { expect, test } from "@playwright/test";

for (const theme of ["light", "dark", "paper"]) {
  test(`${theme}: source mode stays transparent and rich code keeps its background`, async ({ page }, testInfo) => {
    await page.goto("/tests/browser/editor-style.html");
    await page.evaluate((theme) => {
      document.documentElement.dataset.theme = theme;
    }, theme);

    for (const id of ["empty-source", "filled-source"]) {
      await expect(page.locator(`#${id} > .mbe-source`)).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
    }

    const code = page.locator("#rich-code > .mbe-block");
    await expect(code).toBeVisible();
    const expected = await code.evaluate(() => {
      const sample = document.createElement("div");
      sample.style.backgroundColor = "var(--mu-well)";
      document.body.append(sample);
      const color = getComputedStyle(sample).backgroundColor;
      sample.remove();
      return color;
    });
    expect(expected).not.toBe("rgba(0, 0, 0, 0)");
    await expect(code).toHaveCSS("background-color", expected);
    await page.locator("main").screenshot({ path: testInfo.outputPath(`${theme}.png`) });
  });
}

for (const id of ["reading-tasks", "editing-tasks"]) {
  test(`${id}: centers the checkbox on the first wrapped line and strikes only while checked`, async ({ page }) => {
    await page.goto("/tests/browser/editor-style.html");
    const rows = page.locator(`#${id} [data-list-type=task]`);
    const row = rows.first();
    const checkbox = row.getByRole("checkbox");
    const label = row.locator(".mbe-content");
    const childLabel = rows.nth(1).locator(".mbe-content");
    await expect(page.locator(`#${id} h1`)).toHaveCSS("font-size", "17px");
    await expect(label).toHaveCSS("font-size", "16px");
    await expect(label).toHaveCSS("line-height", "27px");
    await expect(label.locator("strong")).toHaveText("Prepare");

    const { checkboxCenter, firstLineCenter, wrapped } = await row.evaluate((element) => {
      const content = element.querySelector<HTMLElement>(".mbe-content")!;
      const box = element.querySelector("input")!.getBoundingClientRect();
      const lineHeight = Number.parseFloat(getComputedStyle(content).lineHeight);
      const text = content.getBoundingClientRect();
      return {
        checkboxCenter: box.top + box.height / 2,
        firstLineCenter: text.top + lineHeight / 2,
        wrapped: text.height > lineHeight,
      };
    });
    expect(wrapped).toBe(true);
    expect(Math.abs(checkboxCenter - firstLineCenter)).toBeLessThan(1);

    await expect(label).toHaveCSS("text-decoration-line", "none");
    await checkbox.click();
    await expect(checkbox).toBeChecked();
    await expect(label).toHaveCSS("text-decoration-line", "line-through");
    await expect(childLabel).toHaveCSS("text-decoration-line", "none");
    await rows.nth(1).getByRole("checkbox").click();
    await expect(childLabel).toHaveCSS("text-decoration-line", "line-through");
    await checkbox.click();
    await expect(checkbox).not.toBeChecked();
    await expect(label).toHaveCSS("text-decoration-line", "none");
    await expect(childLabel).toHaveCSS("text-decoration-line", "line-through");
  });
}

test("a completed multi-paragraph task leaves its nested task independent", async ({ page }) => {
  await page.goto("/tests/browser/editor-style.html");
  const tasks = page.locator("#nested-tasks");
  const parentText = tasks.getByText("Parent task", { exact: true });
  const secondParagraph = tasks.getByText("Second paragraph", { exact: true });
  const childText = tasks.getByText("Nested task", { exact: true });
  await expect(parentText).toHaveCSS("text-decoration-line", "line-through");
  await expect(secondParagraph).toHaveCSS("text-decoration-line", "line-through");
  await expect(childText).toHaveCSS("text-decoration-line", "none");
  // A decoration on their common ancestor would still draw a line through the child.
  await expect(tasks.locator(".mbe-content").first()).toHaveCSS("text-decoration-line", "none");

  await expect(tasks.getByRole("checkbox").first()).toBeChecked();
  await expect(tasks.getByRole("checkbox").nth(1)).not.toBeChecked();
});
