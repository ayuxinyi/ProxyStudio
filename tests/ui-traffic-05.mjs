const task = await taskSpace(1);
const page = task.page('p1');
await page.cdp('Emulation.clearDeviceMetricsOverride');
await page.reload();
await page.click('loc=role:button[name="应用启动器"]');
await page.waitForSelector('.application-row',{state:'visible'});
console.log(await page.snapshot());
