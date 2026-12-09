/* song dashboard logic — vanilla JS, no dependencies. */
(() => {
  "use strict";

  const KEY_STORAGE = "song_api_key";
  let apiKey = localStorage.getItem(KEY_STORAGE) || "";

  const $ = (sel) => document.querySelector(sel);
  const statusEl = $("#status");

  function setStatus(msg) {
    if (statusEl) statusEl.textContent = msg || "";
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({}, opts.headers || {});
    if (apiKey) headers["X-Song-Key"] = apiKey;
    let res;
    try {
      res = await fetch(path, Object.assign({}, opts, { headers }));
    } catch (netErr) {
      throw new Error("network error: " + netErr.message);
    }
    if (!res.ok) {
      let msg = String(res.status);
      try {
        const j = await res.json();
        if (j && j.error) msg = j.error;
      } catch (_) { /* non-JSON body */ }
      throw new Error(msg);
    }
    return res;
  }

  function promptKey() {
    const dlg = $("#key-dialog");
    if (!dlg) return Promise.resolve(!!apiKey);
    return new Promise((resolve) => {
      const input = $("#key-input");
      input.value = "";
      dlg.showModal();
      const onClose = () => {
        dlg.removeEventListener("close", onClose);
        if (input.value.trim()) {
          apiKey = input.value.trim();
          localStorage.setItem(KEY_STORAGE, apiKey);
        }
        resolve(!!apiKey);
      };
      dlg.addEventListener("close", onClose);
    });
  }

  function fmtBytes(n) {
    if (n < 1024) return n + " B";
    const units = ["KiB", "MiB", "GiB"];
    let v = n / 1024, i = 0;
    while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
    return v.toFixed(1) + " " + units[i];
  }

  function fmtDate(iso) {
    const d = new Date(iso);
    return Number.isNaN(d.getTime()) ? "" : d.toLocaleString();
  }

  function button(label, cls, onClick) {
    const b = document.createElement("button");
    b.className = "btn " + cls;
    b.type = "button";
    b.textContent = label;
    b.addEventListener("click", onClick);
    return b;
  }

  function emptyCard(text) {
    const c = document.createElement("article");
    c.className = "card";
    const p = document.createElement("p");
    p.className = "meta";
    p.textContent = text;
    c.appendChild(p);
    return c;
  }

  async function renderResources() {
    const grid = $("#resource-grid");
    if (!grid) return;
    let items;
    try {
      items = await (await api("/api/resources")).json();
    } catch (e) {
      setStatus("resources: " + e.message);
      return;
    }
    grid.replaceChildren();
    if (!items.length) {
      grid.appendChild(emptyCard("No resources stored yet — upload one above."));
      return;
    }
    for (const r of items) {
      const card = document.createElement("article");
      card.className = "card";

      const title = document.createElement("a");
      title.className = "card-title";
      title.href = "/" + r.path;
      title.textContent = r.path;

      const meta = document.createElement("p");
      meta.className = "meta";
      meta.textContent = fmtBytes(r.size) + " · " + fmtDate(r.mod_time);

      const actions = document.createElement("div");
      actions.className = "card-actions";
      actions.appendChild(button("Delete", "danger", () => removeResource(r.path)));

      card.append(title, meta, actions);
      grid.appendChild(card);
    }
  }

  async function removeResource(path) {
    if (!(await promptKey())) return;
    if (!window.confirm("Delete resource " + path + "?")) return;
    try {
      await api("/api/resources/" + path, { method: "DELETE" });
    } catch (e) {
      setStatus(e.message);
      return;
    }
    renderResources();
  }

  async function renderComponents() {
    const grid = $("#component-grid");
    if (!grid) return;
    let items;
    try {
      items = await (await api("/api/components")).json();
    } catch (e) {
      setStatus("components: " + e.message);
      return;
    }
    grid.replaceChildren();
    if (!items.length) {
      grid.appendChild(emptyCard("No components yet."));
      return;
    }
    for (const c of items) {
      const card = document.createElement("article");
      card.className = "card";

      const title = document.createElement("span");
      title.className = "card-title";
      title.textContent = 'component "' + c.name + '"';

      const meta = document.createElement("p");
      meta.className = "meta";
      meta.textContent = fmtBytes(c.size) + " · " + fmtDate(c.mod_time);

      const ta = document.createElement("textarea");
      ta.className = "code";
      ta.spellcheck = false;

      const actions = document.createElement("div");
      actions.className = "card-actions";
      let open = false;
      const editBtn = button("Edit", "", async () => {
        if (!open) {
          try {
            ta.value = await (await api("/api/components/" + c.name)).text();
          } catch (e) {
            setStatus(e.message);
            return;
          }
        }
        open = !open;
        ta.classList.toggle("open", open);
        editBtn.textContent = open ? "Close" : "Edit";
      });
      const saveBtn = button("Save", "primary", async () => {
        if (!(await promptKey())) return;
        try {
          await api("/api/components/" + c.name, { method: "PUT", body: ta.value });
        } catch (e) {
          setStatus(e.message);
          return;
        }
        renderComponents();
      });
      actions.append(editBtn, saveBtn, button("Delete", "danger", () => removeComponent(c.name)));

      card.append(title, meta, ta, actions);
      grid.appendChild(card);
    }
  }

  async function removeComponent(name) {
    if (!(await promptKey())) return;
    if (!window.confirm("Delete component \"" + name + "\"?")) return;
    try {
      await api("/api/components/" + name, { method: "DELETE" });
    } catch (e) {
      setStatus(e.message);
      return;
    }
    renderComponents();
  }

  const uploadForm = $("#upload-form");
  if (uploadForm) {
    uploadForm.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      const fileInput = $("#upload-file");
      const file = fileInput.files && fileInput.files[0];
      if (!file) return;
      if (!(await promptKey())) return;
      try {
        await api("/api/resources/" + encodeURIComponent(file.name), { method: "PUT", body: file });
        setStatus("Stored " + file.name);
        fileInput.value = "";
        renderResources();
      } catch (e) {
        setStatus(e.message);
      }
    });
  }

  const refresh = $("#refresh");
  if (refresh) {
    refresh.addEventListener("click", () => { renderResources(); renderComponents(); });
  }

  // /docs page: show the raw spec.
  const specEl = $("#spec");
  if (specEl) {
    fetch("/openapi.yaml")
      .then((r) => r.text())
      .then((t) => { specEl.textContent = t; })
      .catch(() => { specEl.textContent = "(spec unavailable)"; });
  }

  renderResources();
  renderComponents();
})();
