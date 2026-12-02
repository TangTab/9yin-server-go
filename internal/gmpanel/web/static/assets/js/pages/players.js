// players.js —— 在线角色：状态计数片（可点筛选）+ 搜索 / 场景 / 状态过滤 +
// 名单表（详情抽屉 / 踢下线）。名单来自 /api/players（world echo plist）：名单
// 按需取，本页开着时 5s 一取；world 不可达时给出原因。
(function () {
  "use strict";
  const { h, icon, btn, card, table, chip, pstateBadge } = UI;

  Pages.players = {
    title: "在线角色",
    desc: "world echo plist 在册名单",
    icon: "users",
    badge: () => {
      const n = S.online; // 总览轮询里的 echo players 计数（不为此再打名单）
      return n > 0 ? String(n) : null;
    },
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);
      let fState = "", fScene = "", kw = "", stateSig = null, sceneSig = null;

      const chips = h("div", { class: "chips" });
      const search = h("input", { class: "inp mono", placeholder: "账号 / 角色名…", style: "width:220px", onInput: () => { kw = search.value.trim().toLowerCase(); render(); } });
      const sceneSel = h("select", { class: "sel", style: "max-width:220px", onchange: () => { fScene = sceneSel.value; render(); } }, [h("option", { value: "" }, ["全部场景"])]);
      const stateSel = h("select", { class: "sel", onchange: () => { fState = stateSel.value; render(); } }, [h("option", { value: "" }, ["全部状态"])]);
      const countTxt = h("span", { class: "dim ellipsis", style: "font-size:12px;max-width:420px" });
      root.appendChild(h("div", { class: "toolbar" }, [search, sceneSel, stateSel, countTxt, h("span", { class: "grow" }), chips]));

      const t = table([{ title: "账号" }, { title: "角色" }, { title: "状态" }, { title: "场景" }, { title: "在线时长", cls: "num" }, { title: "登录时间", cls: "num" }, { title: "最近活跃" }, { title: "操作" }]);
      root.appendChild(card({ title: "在册名单", icon: "users", sub: "含登录链各态；在线 = 已进场。点击行查看详情", flush: true, body: t.el }).el);

      const stop = (e) => e.stopPropagation();

      function kick(p) {
        const who = p.name || p.account;
        UI.confirm({
          title: "踢下线 " + who,
          message: "走 world → entry 断开帧，存档按正常下线链落库。",
          tone: "danger",
          okText: "踢下线",
        }).then((ok) => {
          if (!ok) return;
          S.kick(who).then((msg) => {
            UI.toast(msg || "已发送下线", "warn", "踢下线");
            UI.setOp("■ 踢下线 " + who);
            return S.loadPlayers(true); // 踢完强制重取，不等缓存
          }).then(render, (e) => UI.toast(e.message, "error", "踢下线"));
        });
      }

      function row(p) {
        const ops = h("div", { class: "ops" }, [
          btn("详情", { icon: "eye", sm: true, cls: "btn-ghost", onClick: (e) => { stop(e); Shared.roleDrawer(p); } }),
          btn("踢下线", { icon: "logout", sm: true, cls: "btn-danger", onClick: (e) => { stop(e); kick(p); } }),
        ]);
        return h("tr", { class: "clickable", onClick: () => Shared.roleDrawer(p) }, [
          h("td", { class: "mono" }, [p.account]),
          h("td", {}, [h("b", {}, [p.name || "-"])]),
          h("td", {}, [pstateBadge(p.state)]),
          h("td", {}, [S.playerScene(p), p.sceneKey ? h("span", { class: "tag", style: "margin-left:6px" }, [p.sceneKey]) : null]),
          h("td", { class: "num" }, [p.state === "Online" && p.loginAt > 0 ? UI.fmtUp(Date.now() / 1000 - p.loginAt) : "-"]),
          h("td", { class: "num" }, [p.loginAt > 0 ? UI.fmtDT(p.loginAt * 1000) : "-"]),
          h("td", { class: "dim" }, [p.activeAt > 0 ? UI.ago(p.activeAt * 1000) : "-"]),
          h("td", {}, [ops]),
        ]);
      }

      function render() {
        const byState = {};
        for (const p of S.players) byState[p.state] = (byState[p.state] || 0) + 1;
        const online = byState.Online || 0;
        chips.replaceChildren(...[
          ["在册", S.players.length, ""], ["在线", online, "Online"], ["排队", byState.Queuing || 0, "Queuing"],
          ["登录链", (byState.Logging || 0) + (byState.Getting || 0) + (byState.Logged || 0) + (byState.Choosing || 0), "login"],
          ["其它", S.players.length - online - (byState.Queuing || 0) - (byState.Logging || 0) - (byState.Getting || 0) - (byState.Logged || 0) - (byState.Choosing || 0), "other"],
        ].map(([l, v, st]) => {
          const ch = chip(l, v, () => { fState = fState === st ? "" : st; stateSel.value = fState; render(); }, !!st && fState === st);
          return ch;
        }));
        const states = [...new Set(S.players.map((p) => p.state))].sort();
        if (states.join() !== stateSig) { // 选项集没变不重建（否则会关掉正在展开的下拉框）
          stateSig = states.join();
          stateSel.replaceChildren(h("option", { value: "" }, ["全部状态"]), ...states.map((s) => h("option", { value: s }, [(UI.PSTATE[s] || [null, s])[1]])));
        }
        stateSel.value = [...stateSel.options].some((o) => o.value === fState) ? fState : "";
        const match = (p) => {
          if (fState === "login") return ["Logging", "Getting", "Logged", "Choosing"].includes(p.state);
          if (fState === "other") return p.state !== "Online" && p.state !== "Queuing" && !["Logging", "Getting", "Logged", "Choosing"].includes(p.state);
          return !fState || p.state === fState;
        };
        let list = S.players.filter(match);
        if (fScene) list = list.filter((p) => (p.sceneKey || "#" + p.scene) === fScene);
        if (kw) list = list.filter((p) => (p.account || "").toLowerCase().includes(kw) || (p.name || "").toLowerCase().includes(kw));
        list.sort((a, b) => b.loginAt - a.loginAt);
        countTxt.textContent = S.playersError ? S.playersError : "共 " + S.players.length + " 条在册" + (list.length !== S.players.length ? "，匹配 " + list.length + " 条" : "");
        countTxt.title = countTxt.textContent;
        countTxt.style.color = S.playersError ? "var(--danger)" : "";
        t.setRows(!S.services.length ? [] : S.playersError && !S.players.length ? [UI.emptyRow(8, S.playersError, "circle-alert")]
          : !S.players.length ? [UI.emptyRow(8, "（空——world 无在册玩家）", "users")]
            : list.length ? list.map(row) : [UI.emptyRow(8, "没有匹配的玩家", "search")]);
      }

      // 场景下拉：名单里出现过的场景（键 + 中文名），名单变化时重建、保留选中项
      function renderScenes() {
        const keys = [...new Set(S.players.map((p) => p.sceneKey || (p.scene ? "#" + p.scene : "")).filter(Boolean))].sort();
        const sig = keys.join() + "|" + S.sceneSource;
        if (sig !== sceneSig) {
          sceneSig = sig;
          const opts = [h("option", { value: "" }, ["全部场景"])];
          for (const k of keys) {
            const name = S.sceneName(k);
            opts.push(h("option", { value: k }, [k.startsWith("#") ? "场景号 " + k.slice(1) : name && name !== k ? name + "（" + k + "）" : k]));
          }
          sceneSel.replaceChildren(...opts);
        }
        sceneSel.value = keys.includes(fScene) ? fScene : "";
        if (sceneSel.value === "") fScene = "";
      }
      const renderAll = () => { renderScenes(); render(); };
      S.loadScenes().then(renderAll); // 场景中文名表（取不到只显示键）
      // 名单按需取：挂载即取一次，之后每拍刷新时 5s 内的缓存直接用
      const refresh = async () => {
        await S.loadPlayers(false, 5000);
        renderAll();
      };
      refresh();
      return { refresh };
    },
  };
})();
