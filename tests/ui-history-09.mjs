const task=await taskSpace(2),page=task.page('p1');
await page.fill('@86','C:\\Apps\\sample.exe');
await page.waitForFunction(()=>document.querySelector('.mode-detection')?.textContent.includes('推荐：'));
console.log(await page.evaluate(()=>({automatic:document.querySelector('.app-editor select').value,result:document.querySelector('.mode-detection').textContent})));
await page.selectOption('.app-editor select',{value:'WebView2'});
console.log(await page.evaluate(()=>({manual:document.querySelector('.app-editor select').value,help:document.querySelector('.mode-explanation').textContent,autoHidden:!document.querySelector('.mode-detection')})));
await page.click('button[aria-label="关闭"]');
await task.finish({keep:[]});
