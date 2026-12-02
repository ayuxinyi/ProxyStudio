const task=await taskSpace('proxy-studio-history-v34');
const page=task.page('p1');
await page.goto('http://127.0.0.1:5187');
await page.evaluate(async()=>{
 const {api}=await import('/src/api.ts');
 const month=new Date().getFullYear()+'-'+String(new Date().getMonth()+1).padStart(2,'0');
 const rows=[{date:month+'-05',appId:'magpie',name:'magpie（演示）',upload:2000000,download:72000000},{date:month+'-18',appId:'magpie',name:'magpie（演示）',upload:1000000,download:12000000},{date:month+'-18',appId:'browser',name:'Chrome（演示）',upload:3000000,download:40000000},{date:month+'-30',appId:'magpie',name:'magpie（演示）',upload:500000,download:8000000}];
 api.TrafficHistory=async(start,end)=>({rows:rows.filter(r=>r.date>=start&&r.date<=end),warning:'',timezone:'测试本地日期'});
});
console.log({space:task.spaceId});
console.log(await page.snapshot());
