const task=await taskSpace(2),page=task.page('p1');
await page.click('@3');
await page.waitForSelector('.apps-page',{state:'visible'});
console.log(await page.snapshot());
