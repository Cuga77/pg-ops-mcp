"use strict";

const $ = (selector) => document.querySelector(selector);
const actions = ["#incident", "#scan", "#fix", "#reset"];
const descriptions = {
  "tools/list": "Какие инструменты доступны?",
  check_locks_and_bloat: "Кто удерживает заказ?",
  inspect_broker_lag: "Что ждёт доставки или ACK?",
  inspect_slow_queries: "Какой запрос дороже всего?",
  explain_query: "Как PostgreSQL ищет заказы?",
};
let selected, remedy, pendingCheck;
const frames = [];
let busy = false;

function element(tag, value, className) {
  const el = document.createElement(tag);
  if (value !== undefined) el.textContent = value;
  if (className) el.className = className;
  return el;
}
function message(value, error = false) {
  $("#hint").textContent = value;
  $("#hint").classList.toggle("failed", error);
}
function controls(primary) {
  for (const id of actions) {
    const button = $(id);
    button.disabled = busy || (id === "#fix" && !remedy?.action);
    if (primary) button.classList.toggle("primary", primary === id);
  }
  $("#fix").textContent = "3. " + (remedy?.label ?? "Исправить на стенде");
}
async function post(path, action) {
  const res = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ action }),
    signal: AbortSignal.timeout(20000),
  });
  if (!res.ok) throw new Error((await res.text()).trim());
  return res.json();
}
function renderFrame(i) {
  selected = frames[i];
  const { request, response, data } = selected;
  const tool = request.params.name || request.method;
  for (const [pos, button] of [...$("#calls").children].entries())
    button.setAttribute("aria-pressed", String(pos === i));
  $("#request").replaceChildren(
    element("span", `↑  #${request.id}  ·  ${request.method}`),
    element(
      "code",
      request.method === "tools/list"
        ? "tools/list"
        : tool + "  " + JSON.stringify(request.params.arguments ?? {}),
    ),
  );
  const reply = $("#reply");
  reply.replaceChildren(element("span", `↓  #${response.id}  ·  pg-ops-mcp`));
  function line(label, value) {
    const row = element("div", undefined, "pair");
    row.append(element("code", label), element("b", String(value)));
    reply.append(row);
  }
  if (tool === "tools/list") {
    for (const entry of data.tools) line(entry.name, "доступен");
  } else if (tool === "check_locks_and_bloat") {
    line("active_locks.length", data.active_locks.length);
    for (const lock of data.active_locks) {
      line("blocking_pid", lock.blocking_pid);
      line("blocking_state", lock.blocking_state);
      line("blocked_pid", lock.blocked_pid);
      reply.append(element("code", lock.blocked_query, "sample"));
    }
    line("long_transactions.length", data.long_transactions.length);
  } else if (tool === "inspect_broker_lag") {
    for (const stream of data.streams) {
      line("stream", stream.name);
      for (const consumer of stream.consumers) {
        line("consumer", consumer.consumer);
        line("num_pending", consumer.num_pending);
        line("num_ack_pending", consumer.num_ack_pending);
      }
    }
  } else if (tool === "inspect_slow_queries") {
    line("result.length", data.length);
    for (const row of data.slice(0, 3)) {
      reply.append(element("code", row.query, "sample"));
      line("total_exec_ms", row.total_exec_ms.toFixed(3));
    }
  } else {
    const plan = data[0].Plan;
    for (const key of [
      "Node Type",
      "Index Name",
      "Actual Rows",
      "Rows Removed by Filter",
      "Shared Hit Blocks",
      "Shared Read Blocks",
    ]) {
      if (plan[key] != null) line(key, plan[key]);
    }
  }
  $("#raw").disabled = false;
}

async function rpc(name) {
  message("Клиент вызывает " + name + "…");
  const { request, response } = await post("/api/mcp", name);
  if (request.id !== response.id || response.error || response.result.isError)
    throw new Error("Сервер отклонил запрос " + name);
  const data = name === "tools/list" ? response.result : JSON.parse(response.result.content[0].text);
  const button = element("button");
  const i = frames.push({ request, response, data }) - 1;
  button.append(
    element("small", "#" + request.id),
    element("code", name),
    element("span", descriptions[name]),
  );
  button.onclick = () => renderFrame(i);
  $("#calls").append(button);
  renderFrame(i);
  $("#status").textContent = "MCP подключён";
  $("#status").classList.add("live");
  return data;
}

function verdict(title, detail, kind = "idle") {
  $("#verdict").className = kind;
  $("#symbol").textContent = kind === "issue" ? "!" : kind === "ok" ? "✓" : "?";
  $("#finding").textContent = title;
  $("#reason").textContent = detail;
}

// Derive the diagnosis solely from returned tool data. The simulator sends
// an empty acknowledgement and has no channel for passing a scenario ID.
function diagnose(locks, broker, explain) {
  const lock = locks.active_locks[0];
  const consumer = broker.streams.flatMap((s) => s.consumers).find((c) => c.num_pending || c.num_ack_pending);
  const plan = explain?.[0].Plan;
  // MCP redacts the status literals in both UPDATEs.
  const orderUpdate = /^UPDATE orders SET status = .+ WHERE id = \$1$/;
  if (lock && !(orderUpdate.test(lock.blocking_query) && orderUpdate.test(lock.blocked_query)))
    return {
      tool: "check_locks_and_bloat",
      lock,
      title: `Внешняя транзакция ${lock.blocking_pid} задерживает процесс ${lock.blocked_pid}`,
      detail:
        "Сверьте оба PID с терминалом. MCP видит чужую блокировку. Освободить её может владелец транзакции. После завершения команды повторите проверку.",
    };
  if (lock)
    return {
      tool: "check_locks_and_bloat",
      lock,
      action: "unlock",
      label: "Освободить заказ",
      title: `Процесс ${lock.blocking_pid} блокирует процесс ${lock.blocked_pid}`,
      detail: `PostgreSQL вернул пару blocking_pid и blocked_pid. Состояние блокирующего процесса — ${lock.blocking_state}. Откатим транзакцию стенда и проверим, исчезла ли эта пара.`,
    };
  if (consumer)
    return {
      tool: "inspect_broker_lag",
      consumer,
      action: "drain",
      label: "Обработать очередь",
      title: `У обработчика ${consumer.consumer} остались заказы`,
      detail: `JetStream ещё не доставил ${consumer.num_pending} сообщений. Ещё ${consumer.num_ack_pending} уже доставлены, но ждут ACK. Получим остаток и подтвердим приём.`,
    };
  if (plan?.["Node Type"] === "Seq Scan" && plan["Rows Removed by Filter"] > plan["Actual Rows"])
    return {
      tool: "explain_query",
      plan,
      action: "optimize",
      label: "Добавить индекс",
      title: "Поиск заказов просматривает всю таблицу",
      detail: `Для клиента № 42 PostgreSQL нашёл ${plan["Actual Rows"]} строк и отбросил ${plan["Rows Removed by Filter"]}. Проверим тот же запрос с индексом по user_id.`,
    };
  return null;
}

function clearTrace() {
  frames.length = 0;
  selected = null;
  $("#raw").disabled = true;
  for (const id of ["#calls", "#request", "#reply"]) $(id).replaceChildren();
}
async function scan() {
  clearTrace();
  const catalog = await rpc("tools/list");
  const names = new Set(catalog.tools.map((tool) => tool.name));
  const read = async (tool) => {
    if (!names.has(tool)) throw new Error("Сервер не предоставил инструмент " + tool);
    return rpc(tool);
  };
  const locks = await read("check_locks_and_bloat");
  const broker = await read("inspect_broker_lag");
  const stats = await read("inspect_slow_queries");
  // Statistics can contain a bind parameter or a literal. Only explain the
  // fixed example, never execute the text retrieved from pg_stat_statements.
  const history = stats.some((row) =>
    /^SELECT id, amount_cents FROM orders WHERE user_id = (?:\$1|[0-9]+)$/.test(row.query),
  );
  const explain = history ? await read("explain_query") : null;
  remedy = diagnose(locks, broker, explain);
  if (remedy) {
    renderFrame(frames.findIndex((f) => f.request.params.name === remedy.tool));
    verdict(remedy.title, remedy.detail, "issue");
  } else {
    const plan = explain?.[0].Plan;
    const previous = pendingCheck;
    const worker = broker.streams
      .flatMap((s) => s.consumers)
      .find((c) => c.consumer === previous?.consumer?.consumer);
    renderFrame(
      previous
        ? Math.max(
            0,
            frames.findIndex((f) => f.request.params.name === previous.tool),
          )
        : 0,
    );
    if (previous?.lock) {
      verdict(
        "Заказ больше не заблокирован",
        `Раньше процесс ${previous.lock.blocked_pid} ждал процесс ${previous.lock.blocking_pid}. Теперь в active_locks нет ожидающих процессов.`,
        "ok",
      );
    } else if (previous?.consumer && worker) {
      verdict(
        "Очередь разобрана",
        `Не доставлено — ${previous.consumer.num_pending} → ${worker.num_pending}. Ждут ACK — ${previous.consumer.num_ack_pending} → ${worker.num_ack_pending}.`,
        "ok",
      );
    } else if (previous?.plan && plan?.["Index Name"] === "orders_user_idx") {
      verdict(
        "PostgreSQL использует индекс",
        `${previous.plan["Node Type"]} → ${plan["Node Type"]}. Отброшено строк — ${previous.plan["Rows Removed by Filter"]} → ${plan["Rows Removed by Filter"] ?? 0}. Найдено — ${plan["Actual Rows"]}.`,
        "ok",
      );
    } else {
      verdict(
        "Проверенные признаки сбоя не найдены",
        "Нет ожидающих блокировок и отставания очереди. " +
          (plan
            ? `План поиска — ${plan["Node Type"]}.`
            : "В статистике нет знакомого запроса истории заказов.") +
          " Для независимой проверки запустите make demo-lock во втором терминале и нажмите «Проверить через MCP».",
        "ok",
      );
    }
  }
  pendingCheck = null;
  message(`Получено ответов от сервера — ${frames.length}. В журнале можно открыть каждый запрос и ответ.`);
  return remedy ? (remedy.action ? "#fix" : "#scan") : "#incident";
}

async function act(id) {
  if (busy) return;
  busy = true;
  controls();
  let next = "#scan";
  try {
    if (id === "#scan") {
      verdict("Идёт проверка", "Ожидаем ответы сервера.");
      pendingCheck = remedy ?? pendingCheck;
      remedy = null;
      next = await scan();
    } else {
      const previous = remedy;
      const action = id === "#fix" ? previous.action : id.slice(1);
      message("Стенд меняет тестовые данные…");
      await post("/api/run", action);
      remedy = null;
      pendingCheck = id === "#fix" ? previous : null;
      if (id !== "#fix") clearTrace();
      if (id === "#incident") {
        verdict(
          "Причина сбоя неизвестна",
          "Запустите проверку. Клиенту доступны только ответы MCP. Блокировки в демо снимаются автоматически через минуту.",
        );
      } else if (id === "#reset") {
        verdict("Стенд сброшен", "Проверьте исходное состояние или создайте скрытый сбой.");
      } else {
        verdict(
          "Стенд выполнил действие. Результат ещё не проверен",
          "Сейчас видны предыдущие ответы. Нажмите «Проверить через MCP», чтобы сравнить с новым состоянием.",
        );
      }
      message(
        id === "#fix"
          ? "Сохранён журнал до изменения. Нужна повторная проверка."
          : "Действие стенда завершено. Запросов к MCP ещё не было.",
      );
    }
  } catch (error) {
    message(error.message, true);
    if (error instanceof TypeError) {
      $("#status").textContent = "Нет связи";
      $("#status").classList.remove("live");
    }
    verdict(
      "Диагностика не завершена",
      "Проверьте подключение и повторите запрос. Частичного ответа недостаточно для вывода.",
    );
  } finally {
    busy = false;
    controls(next);
  }
}
for (const id of actions) $(id).onclick = () => act(id);
$("#raw").onclick = () => {
  const { request, response } = selected;
  $("dialog pre").textContent = JSON.stringify({ request, response }, null, 2);
  $("dialog").showModal();
};
$("#close").onclick = () => $("dialog").close();
act("#scan");
