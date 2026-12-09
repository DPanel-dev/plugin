import React, { useState } from 'react';
import { createRoot } from 'react-dom/client';

const label = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i;

function App() {
  const [domain, setDomain] = useState('');
  const [container, setContainer] = useState('');
  const [port, setPort] = useState('');
  const [notice, setNotice] = useState('');
  const host = domain.trim();
  const name = container.trim();
  let error = '';
  if (host.length > 253 || !host.includes('.') || !host.split('.').every(part => label.test(part))) {
    error = '请输入完整域名，例如 app.example.com。';
  } else if (!label.test(name)) {
    error = '请输入容器的网络别名，只用字母、数字和连字符。';
  } else if (!/^\d{1,5}$/.test(port) || Number(port) < 1 || Number(port) > 65535) {
    error = '请输入 1–65535 之间的容器端口。';
  }
  const preview = error ? '' : `${host} {\n    reverse_proxy ${name}:${Number(port)}\n}`;
  async function copy() {
    try {
      await navigator.clipboard.writeText(preview);
      setNotice('已复制，规则尚未应用。');
    } catch {
      setNotice('请选中预览文本并手动复制。');
    }
  }
  return <section onChange={() => setNotice('')}>
    <h1>容器反向代理</h1>
    <p>生成 Caddy 配置草稿。此页面不会保存或应用规则。</p>
    <label>访问域名<input placeholder="app.example.com" value={domain} onChange={e => setDomain(e.target.value)} /></label>
    <label>目标容器或网络别名<input placeholder="my-app" value={container} onChange={e => setContainer(e.target.value)} /></label>
    <label>容器端口<input inputMode="numeric" placeholder="8080" value={port} onChange={e => setPort(e.target.value)} /></label>
    <h2>配置预览</h2>
    {error && <p>{error}</p>}
    <textarea aria-label="Caddy 配置预览" rows="4" value={preview} readOnly />
    <button disabled={!preview} onClick={copy}>复制配置</button>
    <span role="status"> {notice}</span>
  </section>;
}

createRoot(document.getElementById('app')).render(<App />);
