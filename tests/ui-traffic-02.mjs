const task = await taskSpace(1);
const page = task.page('p1');
console.log(await page.evaluate(() => ({small:[...document.querySelectorAll('p,span,small,button,label,input,code')].filter(e=>e.getClientRects().length && parseFloat(getComputedStyle(e).fontSize)<14).map(e=>({text:e.textContent,size:getComputedStyle(e).fontSize})),overflow:document.documentElement.scrollWidth>innerWidth})));
await page.click('loc=role:button[name="流量控制台"]');
console.log(await page.snapshot());
console.log(await page.screenshot({path:'D:/work_xl/demo/代理管理/tests/traffic-desktop.png'}));
