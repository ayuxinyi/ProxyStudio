const task = await taskSpace(1);
const page = task.page('p1');
await page.waitForSelector('.traffic-metrics',{state:'visible'});
console.log(await page.snapshot());
console.log(await page.screenshot({path:'D:/work_xl/demo/代理管理/tests/traffic-desktop-ready.png'}));
