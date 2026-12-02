const task = await taskSpace(1);
const page = task.page('p1');
await page.click('loc=role:button[name="编辑 PowerShell"]');
await page.waitForSelector('.app-editor',{state:'visible'});
console.log(await page.snapshot());
