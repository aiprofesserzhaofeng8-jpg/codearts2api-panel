// Exercise the visible picker and measure the settled layout, including menus above the trigger.
async function openFieldMenu(field, screenshot) {
  const page = field.page();
  await field.click();
  const menu = page.locator('#panel-select-menu-popup:popover-open');
  await menu.waitFor();
  await menu.evaluate(el => Promise.all(el.getAnimations().map(animation => animation.finished)));
  const [anchor, popup] = await Promise.all([field.boundingBox(), menu.boundingBox()]);
  const assert = require('node:assert/strict');
  assert.ok(Math.abs(anchor.width - popup.width) <= 1);
  assert.ok(Math.abs(anchor.x - popup.x) <= 1);
  assert.equal(await menu.getByRole('combobox').count(), 0);
  const original = await field.inputValue();
  await field.click();
  await menu.waitFor({state: 'hidden', timeout: 1500});
  assert.equal(await field.inputValue(), original);
  await field.click();
  await menu.waitFor();
  if (screenshot) await page.screenshot({path:screenshot, animations:'disabled'});
  return menu;
}
module.exports = {openFieldMenu};
