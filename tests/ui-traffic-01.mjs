const task = await taskSpace('proxy-studio-traffic-v33');
const page = task.page('p1');
await page.goto('http://127.0.0.1:5187');
console.log({spaceId:task.spaceId});
console.log(await page.snapshot());
