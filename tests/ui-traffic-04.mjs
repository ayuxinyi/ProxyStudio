const task = await taskSpace(1);
const page = task.page('p1');
await page.evaluate(async () => {
 const {api}=await import('/src/api.ts');
 api.Traffic=async()=>[{appId:'test',name:'测试应用（模拟）',endpoint:'127.0.0.1:41000',upstream:'127.0.0.1:7897',started:'2026-10-30T05:30:00Z',open:true,active:1,requests:1,upload:1024,download:8192,logs:[{id:1,started:'2026-10-30T05:30:00Z',method:'CONNECT',target:'example.com:443',status:'隧道传输中',upload:1024,download:8192,durationMs:2000}]}];
});
await page.waitForSelector('text=example.com:443');
console.log(await page.evaluate(()=>({small:[...document.querySelectorAll('p,span,small,button,label,input,code,td,th')].filter(e=>e.getClientRects().length && parseFloat(getComputedStyle(e).fontSize)<14).length,overflow:document.documentElement.scrollWidth>innerWidth})));
await page.cdp('Emulation.setDeviceMetricsOverride',{width:390,height:844,deviceScaleFactor:1,mobile:true});
console.log(await page.evaluate(()=>({width:innerWidth,scroll:document.documentElement.scrollWidth,small:[...document.querySelectorAll('p,span,small,button,label,input,code,td,th')].filter(e=>e.getClientRects().length && parseFloat(getComputedStyle(e).fontSize)<14).length})));
console.log(await page.screenshot({path:'D:/work_xl/demo/代理管理/tests/traffic-mobile.png'}));
console.log(await page.snapshot());
