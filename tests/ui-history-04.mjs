const task=await taskSpace(2),page=task.page('p1');
console.log(await page.info());
console.log(await page.evaluate(()=>({total:document.querySelector('.history-totals')?.textContent,options:[...document.querySelector('select[aria-label="筛选统计应用"]').options].map(o=>({value:o.value,label:o.textContent})),overflow:document.documentElement.scrollWidth>innerWidth})));
console.log(await page.snapshot());
