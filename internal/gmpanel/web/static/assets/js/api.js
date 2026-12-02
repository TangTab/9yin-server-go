// api.js —— /api 访问层：JSON 进出；网络失败与非 2xx 一律抛 Error（带服务端
// 的 error 文本），调用方按需显示。同源相对路径，无鉴权（面板只绑本机）。
(function () {
  "use strict";

  async function request(url, body) {
    let res;
    try {
      res = await fetch(url, body
        ? { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }
        : { cache: "no-store" });
    } catch (err) {
      throw new Error("面板不可达：" + ((err && err.message) || err));
    }
    let data = null;
    try {
      data = await res.json();
    } catch (e) {
      // 非 JSON 应答（网关错误页等）：按状态码报
    }
    if (!res.ok) throw new Error((data && data.error) || "HTTP " + res.status);
    return data || {};
  }

  window.API = { get: (url) => request(url), post: (url, body) => request(url, body || {}) };
})();
