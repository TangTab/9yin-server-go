// roles.js —— 角色查询：按账号查 nx_roles（含软删 / 跨区服）+ 角色记录抽屉
//（元数据 + 存档快照）+ 封号 / 解封。数据来自 /api/roles、/api/role、
// /api/gm/ban|unban（MySQL 直连）。
(function () {
  "use strict";
  const { h, icon, btn, card, table } = UI;

  Pages.roles = {
    title: "角色查询",
    desc: "nx_roles 按账号检索（含软删 / 跨区服）",
    icon: "search",
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);

      const input = h("input", { class: "inp mono", placeholder: "账号名（精确匹配）", style: "width:260px", autocomplete: "off" });
      input.addEventListener("keydown", (e) => {
        if (e.key === "Enter") query();
      });
      const goBtn = btn("查询", { icon: "search", cls: "btn-primary", onClick: query });
      const stat = h("span", { class: "dim ellipsis", style: "font-size:12px;max-width:520px" });
      root.appendChild(h("div", { class: "toolbar" }, [h("span", { class: "search" }, [icon("search"), input]), goBtn, h("span", { class: "grow" }), stat]));

      const t = table([{ title: "账号" }, { title: "角色" }, { title: "UID" }, { title: "区服", cls: "num" }, { title: "在线" }, { title: "状态" }, { title: "操作" }]);
      root.appendChild(card({ title: "角色记录", icon: "user", sub: "点击行查看详情（元数据 + 存档快照）", flush: true, body: t.el }).el);
      // placeholder 未查询时的占位行。深链直入本页时 overview 可能还没到（db 配置
      // 未知），所以每拍重判到第一次查询为止。
      let queried = false;
      const placeholder = () => {
        const waiting = !S.panel && !S.down;
        t.setRows([UI.emptyRow(7, S.db.configured ? "输入账号名后回车查询" : waiting ? "等待面板…" : "面板未配置 MySQL（env.server 的 NINEYIN_MYSQL_DSN），角色查询不可用", S.db.configured ? "search" : "database")]);
        goBtn.disabled = !S.db.configured;
      };
      placeholder();

      let qSeq = 0; // 最新一次查询序：先查的慢应答回来时不覆盖后查的结果
      async function query() {
        const q = input.value.trim();
        if (!q) {
          UI.toast("请输入账号名", "warn");
          input.focus();
          return;
        }
        queried = true;
        const seq = ++qSeq;
        UI.setOp("查询角色 " + q + " …");
        try {
          const list = await S.searchRoles(q);
          if (seq !== qSeq) return;
          stat.textContent = "「" + q + "」共 " + list.length + " 条";
          stat.style.color = "";
          UI.setOp("✔ 角色查询 " + q + "：" + list.length + " 条");
          t.setRows(list.length ? list.map(row) : [UI.emptyRow(7, "（无角色记录）", "search")]);
        } catch (e) {
          if (seq !== qSeq) return;
          stat.textContent = "查询失败：" + e.message;
          stat.style.color = "var(--danger)";
          UI.setOp("✘ 角色查询 " + q + "：" + e.message);
          UI.toast(e.message, "error", "角色查询");
        }
      }

      function banAction(r, ban) {
        UI.confirm({
          title: ban ? "封号" : "解封",
          message: ban ? "确定封禁账号 " + r.account + "？dc_accounts.status=0 + 清 logged 会话，在线时联动踢下线。" : "恢复账号 " + r.account + " 的登录门（status=1）。",
          tone: ban ? "danger" : "info",
          okText: ban ? "封号" : "解封",
        }).then((ok) => ok && S.setAccountStatus(r.account, ban))
          .then((msg) => msg && UI.toast(msg, "ok", ban ? "封号" : "解封"))
          .catch((e) => UI.toast(e.message, "error", ban ? "封号" : "解封"));
      }

      function row(r) {
        return h("tr", { class: "clickable", onClick: () => Shared.roleDrawer(r) }, [
          h("td", { class: "mono" }, [r.account]),
          h("td", {}, [h("b", {}, [r.name])]),
          h("td", { class: "num" }, [r.uid || "-"]),
          h("td", { class: "num" }, [String(r.serverId)]),
          h("td", {}, [r.online ? h("span", { class: "dot ok", title: "在线" }) : h("span", { class: "dim" }, ["-"])]),
          h("td", {}, [h("span", { class: "badge " + (r.deleted ? "idle" : "ok") }, [h("i", { class: "dot" }), r.deleted ? "已删" : "正常"])]),
          h("td", {}, [h("div", { class: "ops" }, [
            btn("详情", { icon: "eye", sm: true, cls: "btn-ghost", onClick: (e) => { e.stopPropagation(); Shared.roleDrawer(r); } }),
            btn("封号", { icon: "lock", sm: true, cls: "btn-danger", onClick: (e) => { e.stopPropagation(); banAction(r, true); } }),
            btn("解封", { icon: "lock-open", sm: true, cls: "btn-info", onClick: (e) => { e.stopPropagation(); banAction(r, false); } }),
          ])]),
        ]);
      }

      return { refresh: () => { if (!queried) placeholder(); } };
    },
  };
})();
