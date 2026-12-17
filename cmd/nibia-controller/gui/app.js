(function () {
  var BASE = "";
  var ttlTimer = null;
  var nodes = [];
  var credsByNode = {};

  function $(id) { return document.getElementById(id); }

  function escapeHtml(text) {
    if (text == null) return "";
    return String(text)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#039;");
  }

  function msg(text, kind) {
    var el = $("statusMsg");
    el.textContent = text;
    el.className = "msg" + (kind ? " " + kind : "");
    setTimeout(function () { el.textContent = ""; el.className = "msg"; }, 7000);
  }

  function api(method, path, body, okHandler) {
    var PROTO = "2";
    var fetchOpts = {
      method: method,
      headers: {
        "X-Nibia-Protocol": PROTO,
        "X-Nibia-Version": "0.7.0-alpha"
      }
    };
    if (body) {
      fetchOpts.headers["Content-Type"] = "application/json";
      fetchOpts.body = JSON.stringify(body);
    }
    fetch(BASE + path, fetchOpts).then(function (res) {
      return res.json().then(function (data) {
        return { ok: res.ok, status: res.status, data: data };
      });
    }).then(function (result) {
      if (result.ok && okHandler) okHandler(result.data, result.status);
      else if (result.data && result.data.error) msg(result.data.error, "err");
      else msg("request failed (" + result.status + ")", "err");
    }).catch(function (err) {
      msg("network error: " + escapeHtml(err.message), "err");
    });
  }

  function fmtTime(iso) {
    if (!iso) return "\u2014";
    var d = new Date(iso);
    if (isNaN(d.getTime())) return "\u2014";
    var now = new Date();
    var sec = Math.floor((now - d) / 1000);
    if (sec < 60) return "just now";
    var min = Math.floor(sec / 60);
    if (min < 60) return min + " min ago";
    var hr = Math.floor(min / 60);
    if (hr < 24) return hr + " hr ago";
    return Math.floor(hr / 24) + " day ago";
  }

  function statusDot(state) {
    var cls = state === "online" ? "online" : "offline";
    var label = state === "online" ? "Online" : "Offline";
    return '<span class="status"><span class="dot ' + cls + '"></span>' + escapeHtml(label) + '</span>';
  }

  function loadInfo() {
    api("GET", "/v1/info", null, function (data) {
      $("version").textContent = "v" + (data.version || "?");
      $("fingerprint").textContent = (data.fingerprint || "").replace(/:/g, ":");
    });
  }

  function loadData() {
    api("GET", "/v1/nodes", null, function (data) {
      nodes = Array.isArray(data) ? data : [];
      renderNodes();
    });
    api("GET", "/v1/credentials", null, function (data) {
      credsByNode = {};
      (Array.isArray(data) ? data : []).forEach(function (c) {
        credsByNode[c.node_id] = c;
      });
      renderNodes();
    });
  }

  function renderNodes() {
    var body = $("nodesBody");
    var empty = $("empty");
    body.innerHTML = "";
    if (!nodes.length) {
      empty.style.display = "block";
      return;
    }
    empty.style.display = "none";

    nodes.forEach(function (n) {
      var node = n.Node || n;
      var state = n.State || "offline";
      var cred = credsByNode[node.id] || null;
      var credHtml;
      if (cred) {
        credHtml = '<span class="cred-ok">stored</span> <span class="small">(' + escapeHtml(cred.username) + ')</span> <a class="cred-manage" href="#" data-id="' + escapeHtml(node.id) + '">manage</a>';
      } else {
        credHtml = '<span class="cred-none">none</span> <a class="cred-manage" href="#" data-id="' + escapeHtml(node.id) + '">add</a>';
      }

      var address = node.preferred_address || "\u2014";
      var osArch = (node.os || "\u2014") + " / " + (node.arch || "\u2014");
      var lastSeen = fmtTime(node.last_seen || node.updated_at);

      var tr = document.createElement("tr");
      tr.innerHTML =
        '<td>' +
          '<div class="mono" style="font-weight:600">' + escapeHtml(node.name || node.id) + '</div>' +
          '<div class="small mono">' + escapeHtml(node.hostname || "") + '</div>' +
        '</td>' +
        '<td>' + statusDot(state) + '</td>' +
        '<td class="mono">' + escapeHtml(address) + '</td>' +
        '<td class="mono">' + escapeHtml(osArch) + '</td>' +
        '<td class="mono">' + escapeHtml(lastSeen) + '</td>' +
        '<td>' + credHtml + '</td>' +
        '<td>' +
          '<div class="row-actions">' +
            '<button class="sshBtn" data-id="' + escapeHtml(node.id) + '" data-addr="' + escapeHtml(address) + '" data-user="' + escapeHtml(cred ? cred.username : "") + '">Open SSH</button>' +
          '</div>' +
          '<div id="form-' + node.id + '" class="inline-form" style="display:none;margin-top:8px;border-top:1px solid #dddddd;padding-top:10px;"></div>' +
        '</td>';
      body.appendChild(tr);
    });

    // Wire up SSH buttons
    document.querySelectorAll(".sshBtn").forEach(function (btn) {
      btn.addEventListener("click", function (e) {
        e.preventDefault();
        var id = btn.getAttribute("data-id");
        openSSH(id);
      });
    });
    // Wire up credential manage links
    document.querySelectorAll(".cred-manage").forEach(function (a) {
      a.addEventListener("click", function (e) {
        e.preventDefault();
        toggleCredForm(a.getAttribute("data-id"));
      });
    });
  }

  function toggleCredForm(nodeID) {
    var formEl = $("form-" + nodeID);
    if (!formEl) return;
    var visible = formEl.style.display === "block";
    if (visible) {
      formEl.style.display = "none";
      return;
    }
    var cred = credsByNode[nodeID] || { username: "", password: "", key_path: "" };
    formEl.innerHTML =
      '<label>User</label> <input type="text" id="cu-user" value="' + escapeHtml(cred.username) + '">' +
      '<label>Password</label> <input type="password" id="cu-pass" value="' + escapeHtml(cred.password || "") + '">' +
      '<label>Key path</label> <input type="text" id="cu-key" placeholder="/path/to/key" value="' + escapeHtml(cred.key_path || "") + '">' +
      '<button id="cu-save" type="button">Save</button>' +
      '<button id="cu-cancel" type="button">Cancel</button>' +
      (cred.password ? ' <a class="link" id="cu-del" href="#">Delete</a>' : "");
    formEl.style.display = "block";
    $("cu-save").addEventListener("click", function () {
      saveCred(nodeID);
    });
    $("cu-cancel").addEventListener("click", function () {
      formEl.style.display = "none";
    });
    var del = $("cu-del");
    if (del) del.addEventListener("click", function (e) {
      e.preventDefault();
      if (confirm("Remove stored credentials for this machine?")) {
        api("DELETE", "/v1/credentials/" + encodeURIComponent(nodeID), null, function () {
          delete credsByNode[nodeID];
          formEl.style.display = "none";
          loadData();
          msg("Credentials removed.");
        });
      }
    });
  }

  function saveCred(nodeID) {
    var user = $("cu-user").value.trim();
    var pass = $("cu-pass").value;
    var key = $("cu-key").value.trim();
    if (!user) { msg("Username is required.", "err"); return; }
    api("POST", "/v1/credentials", {
      node_id: nodeID,
      username: user,
      password: pass,
      key_path: key
    }, function () {
      $("form-" + nodeID).style.display = "none";
      loadData();
      msg("Credentials saved.");
    });
  }

  function openSSH(nodeID) {
    var node = nodes.find(function (n) { var nn = n.Node || n; return nn.id === nodeID; });
    if (!node) { msg("Node not found.", "err"); return; }
    var nn = node.Node || node;
    var address = nn.preferred_address || "";
    if (!address) { msg("No address for node.", "err"); return; }
    var cred = credsByNode[nodeID] || {};
    var user = cred.username || nn.name || "";
    api("POST", "/v1/ssh/open", { node_id: nodeID }, function (data) {
      if (data.opened) {
        msg("SSH session opened: " + escapeHtml(data.command));
      } else {
        msg("Could not launch SSH handler. Run manually: ssh " + escapeHtml(data.user || user) + "@" + escapeHtml(data.address || address) + "  (" + escapeHtml(data.note || "") + ")", "warn");
      }
    });
  }

  /* ---------- Pairing code ---------- */
  function startPairing() {
    api("POST", "/v1/pairing/code", null, function (data) {
      var box = $("codeBox");
      var codeEl = $("pairCode");
      var ttlEl = $("pairTtl");
      box.style.display = "flex";
      codeEl.textContent = data.code;
      $("copyCode").style.display = "inline-block";
      var expires = new Date(data.expires_at).getTime();
      function tick() {
        var remaining = Math.max(0, Math.floor((expires - Date.now()) / 1000));
        var m = Math.floor(remaining / 60);
        var s = remaining % 60;
        ttlEl.textContent = m + ":" + (s < 10 ? "0" : "") + s;
        if (remaining <= 0) {
          clearInterval(ttlTimer);
          ttlTimer = null;
          box.style.display = "none";
          $("copyCode").style.display = "none";
        }
      }
      tick();
      if (ttlTimer) clearInterval(ttlTimer);
      ttlTimer = setInterval(tick, 1000);
    });
  }

  $("genCode").addEventListener("click", function (e) {
    e.preventDefault();
    startPairing();
  });

  $("copyCode").addEventListener("click", function (e) {
    e.preventDefault();
    var code = $("pairCode").textContent;
    navigator.clipboard.writeText(code).then(function () {
      var old = $("copyCode").textContent;
      $("copyCode").textContent = "Copied";
      setTimeout(function () { $("copyCode").textContent = old; }, 1200);
    });
  });

  /* ---------- Boot ---------- */
  loadInfo();
  loadData();
  setInterval(loadData, 15000);

})();
