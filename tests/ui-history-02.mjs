const task=await taskSpace(2),page=task.page('p1');
await page.click('loc=role:button[name="流量控制台"]');
await page.waitForSelector('.calendar-days',{state:'visible'});
console.log(await page.snapshot());
