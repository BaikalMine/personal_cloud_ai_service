const { test, expect } = require("@playwright/test");
const { assertNoViewportOverflow } = require("./helpers.cjs");

for (const [id, defaultGranted] of [[1, true], [2, false]]) {
  test(`dataset access can be changed for profile ${id}`, async ({ page }) => {
    const url = `/admin/users/${id}?tab=access`;
    await page.goto(url);
    const capability = page.getByRole("checkbox", { name: "Создание датасета персонажа" });
    const save = page.getByRole("button", { name: "Сохранить доступ к датасету" });
    await expect(capability).toBeChecked({ checked: defaultGranted });
    await capability.setChecked(!defaultGranted);
    await save.click();
    await expect(page.getByRole("status").filter({ hasText: "Доступ к датасету обновлён." })).toBeVisible();
    await page.goto(url);
    await expect(capability).toBeChecked({ checked: !defaultGranted });
    await assertNoViewportOverflow(page);
    await capability.setChecked(defaultGranted);
    await save.click();
    await expect(capability).toBeChecked({ checked: defaultGranted });
  });
}
