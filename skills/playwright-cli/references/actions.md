# browser action reference

| action | 关键参数 | 说明 | 默认风险 |
|---|---|---|---|
| open / navigate | url | 打开 http(s) 页面 | allow（网络策略生效） |
| snapshot | — | 标题、文本、链接、表单 | allow |
| text | selector(可选) | 局部/正文文本 | allow |
| html | — | 页面 HTML（截断） | allow |
| click | selector | 点击元素 | ask |
| type | selector, text | 填充输入 | ask |
| press | key, selector(可选) | 按键 | ask |
| eval | js | 页面内执行 JS | ask |
| screenshot | full_page(可选) | 保存 PNG 到 workspace/browser | allow |
| close | — | 关闭浏览器 | allow |
