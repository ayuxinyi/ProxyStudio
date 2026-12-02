const task=await taskSpace(2),page=task.page('p1');
await page.click('loc=role:button[name="添加应用"]');
await page.waitForSelector('.app-editor',{state:'visible'});
console.log(await page.evaluate(()=>({mode:document.querySelector('.app-editor select').value,explanation:document.querySelector('.mode-explanation').textContent})));
console.log(await page.snapshot());
