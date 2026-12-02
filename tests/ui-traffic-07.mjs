const task = await taskSpace(1);
const page = task.page('p1');
await page.selectOption('@39',{value:'WebView2'});
await page.click('@40');
console.log(await page.evaluate(()=>({mode:document.querySelector('.app-editor select').value,monitor:document.querySelector('.observe-toggle input').checked,small:[...document.querySelectorAll('.app-editor p,.app-editor label,.app-editor input,.app-editor button')].filter(e=>parseFloat(getComputedStyle(e).fontSize)<14).length})));
console.log(await page.screenshot({path:'D:/work_xl/demo/代理管理/tests/application-editor-v33.png'}));
await task.finish({keep:[]});
