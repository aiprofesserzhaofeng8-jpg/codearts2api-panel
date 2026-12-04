// User-visible navigation shared by provider smoke tests.
async function selectPlatform(page, provider) {
  const brand = {bedrock: 'claude', vertex: 'gemini'}[provider] || provider;
  const button = page.locator(`[data-account-platform="${brand}"]`);
  if (!await button.isVisible()) await page.locator('#accountPlatformsMore').click();
  await button.click();
  if (brand !== provider) await page.locator(`[data-account-type="${provider}"]`).click();
}
async function selectFilter(page, id, value) {
  const label = await page.locator('#' + id).evaluate((control, id) => {
    const option = Array.from(control.options).find(option => option.value === id);
    if (!option) throw new Error('Unknown upstream: ' + id);
    return option.text;
  }, value);
  await page.locator('#' + id + '-trigger').click();
  const popup = page.locator('#' + id + '-popup');
  const search = popup.getByRole('combobox');
  if (await search.count()) await search.fill(label);
  await popup.getByRole('option', {name: label, exact: true}).click();
}
module.exports = {selectPlatform, selectFilter, selectUpstream:selectFilter};
