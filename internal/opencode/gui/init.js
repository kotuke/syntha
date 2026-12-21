const plugin = require("@opencode/plugin")
const ui = require("@opencode/ui")

// Syntha fills in the socket path and its two sets of engine artwork.
const config = /*CONFIG*/null

module.exports = plugin.defineWindow((ctx) => {
  const process = ctx.GetService("Process")
  const popover = ctx.GetService("Popover")
  const theme = ctx.GetService("Theme")
  const toast = ctx.GetService("Toast")
  const redraw = ctx.CreateSignal()
  const anchor = "syntha-picker"
  let connection, timer, watchdog
  let disposed = false
  let status = null
  let models = []
  let choice = ""
  let pending = ""
  let listing = false
  let connecting = true
  let sweep = 0
  let sweeping = false
  let reducedMotion = false

  // Use the host frame clock, independent of the socket polling interval.
  function needsSweep() {
    return !disposed && !pending && status?.phase === "loading" && status.warmup == null && !reducedMotion
  }

  async function animateLoading() {
    if (sweeping || !needsSweep()) return
    sweeping = true
    sweep = 0
    try {
      while (needsSweep()) {
        const elapsed = await task.wait(1 / 30)
        if (!needsSweep()) break
        sweep = (sweep + elapsed / 2.4) % 1
        redraw.Fire()
      }
    } finally {
      sweeping = false
    }
  }

  function selected() {
    if (!status) return null
    const key = status.active || choice || status.selected
    return models.find((m) => m.key === key) || (status.active ? null : models[0])
  }

  function send(action, key) {
    if (!connection || !connection.Write(JSON.stringify({ action, key }) + "\n")) {
      if (connection) connection.Kill()
      return
    }
    if (action === "list") listing = true
    if (action === "start" || action === "stop") pending = action
    if (action === "status") watch()
  }

  function watch() {
    if (watchdog) task.cancel(watchdog)
    watchdog = task.delay(70, () => { if (connection) connection.Kill() })
  }

  function refresh() {
    if (!listing) send("list")
  }

  function receive(reply) {
    const { action, data, error } = reply
    if (action === "list") {
      listing = false
      if (!error) models = data
      if (!models.some((m) => m.key === choice)) choice = ""
    }
    if (action === "start" || action === "stop") pending = ""
    if (error) {
      toast.Error("Syntha", error)
      if (action !== "list") refresh()
    }
    if (action === "status" || action === "start" || action === "stop") {
      if (action === "status" && watchdog) {
        task.cancel(watchdog)
        watchdog = null
      }
      if (data) {
        if (data.error && (!status || status.error !== data.error)) toast.Error("Syntha", data.error)
        if (!status || status.selected !== data.selected || status.active !== data.active) {
          choice = ""
          refresh()
        }
        status = data
        if (!sweeping && needsSweep()) task.spawn(animateLoading)
      }
      if (action === "status") {
        timer = task.delay(data && data.phase === "loading" ? 0.6 : 2, () => send("status"))
      }
    }
    redraw.Fire()
  }

  // One supervised local client per window. Never invoke a shell or put
  // a model name, user input or credentials on the command line.
  function connect() {
    if (disposed || connection) return
    // Write isn't available until the asynchronous spawn has completed.
    const client = process.Spawn({ program: "/usr/bin/nc", args: ["-U", config.socket],
      stdin: '{"action":"status"}\n', keepStdin: true })
    connection = client
    let partial = ""
    client.Output.Connect((stream, text) => {
      if (disposed || client !== connection || stream !== "stdout") return
      // A large inventory can span multiple pipe reads.
      const lines = (partial + text).split("\n")
      partial = lines.pop()
      for (const line of lines) {
        if (!line.trim()) continue
        try {
          receive(JSON.parse(line))
        } catch {
          client.Kill()
          return
        }
      }
    })
    client.Exited.Connect(() => {
      if (disposed || client !== connection) return
      if (timer) task.cancel(timer)
      if (watchdog) task.cancel(watchdog)
      watchdog = null
      connection = null
      connecting = false
      status = null
      listing = false
      pending = ""
      popover.Close()
      redraw.Fire()
      timer = task.delay(15, connect)
    })
    watch()
  }

  ctx.Disposing.Connect(() => {
    disposed = true
    if (timer) task.cancel(timer)
    if (watchdog) task.cancel(watchdog)
    if (connection) connection.Kill()
  })

  function manage() {
    popover.Close()
    send("manage")
  }

  function choose(model) {
    popover.Close()
    if (status && status.active && status.active !== model.key) {
      toast.Info("Syntha", "Stop the running model before switching.")
      return
    }
    choice = model.key
    redraw.Fire()
  }

  function command(action, key) {
    if (pending || !status) return
    send(action, key)
    redraw.Fire()
  }

  const clickable = Object.freeze({ role: "button", cursor: "pointer", focusable: true, radius: 7,
    align: "center", hover: "surface-hover", press: "surface-press" })
  const title = Object.freeze({ size: 13, color: "text-base", noWrap: true, truncate: true, minW: 0, shrink: true })

  function logo(model, size) {
    return ui.image({ src: config.logos[model.engine][theme.IsDark() ? 1 : 0], w: size, h: size, radius: 4 })
  }

  ctx.AddPopover({
    id: "models", width: 264,
    render() {
      const current = selected()
      const rows = []
      let engine = ""
      for (const model of models) {
        if (model.engine !== engine) {
          engine = model.engine
          rows.push(ui.row({ w: "full", h: 32, px: 9, gap: 7, align: "center" }, [
            logo(model, 15), ui.text(model.engineName, { size: 12, color: "text-weak" }),
          ]))
        }
        const checked = current && current.key === model.key
        const label = `${model.engineName} · ${model.name} ${model.variant}`
        rows.push(ui.row({ ...clickable, w: "full", h: 32, px: 9, gap: 6, key: model.key, label,
          fill: checked ? "surface-selected" : undefined, onPress: () => choose(model) }, [
          checked ? ui.icon("check", { size: 15 }) : ui.box({ w: 15 }),
          ui.text(model.name, { ...title, grow: 1 }),
          ui.text(model.variant, { size: 12, color: "text-weak", noWrap: true, truncate: true, maxW: 96 }),
        ]))
      }
      if (!rows.length) rows.push(ui.text(listing ? "Loading…" : "No installed models", { size: 13, pad: 9 }))
      return ui.frame({ direction: "col", w: 264, pad: 4, radius: 10, fill: "surface-1",
        border: "border-base", borderWidth: 1 }, [
        ui.frame({ direction: "col", w: "full", maxH: 320, scrollY: true, gap: 1, role: "list", focusGroup: true }, rows),
        ui.row({ ...clickable, w: "full", h: 34, px: 9, label: "Manage in Syntha", onPress: manage }, [
          ui.text("Manage in Syntha", { ...title, grow: 1 }), ui.icon("external-link", { size: 14 }),
        ]),
      ])
    },
  })

  function toggle() {
    if (!popover.IsOpen("models")) refresh()
    popover.Toggle({ id: "models", anchorKey: anchor, side: "top", align: "start", gap: 8 })
    redraw.Fire()
  }

  // Paint the row itself. A variable-width child can push the label and
  // chevron across the sidebar. Desktop spaces up to 16 stops evenly.
  function loadingGradient() {
    const known = status.warmup != null
    const fraction = known ? status.warmup : reducedMotion ? 0.5 : (1 - Math.cos(Math.PI * sweep)) / 2
    const fade = known || reducedMotion ? 1 : Math.min(1, 5 * (1 - sweep))
    const dark = theme.IsDark()
    const color = dark ? "#E0B450" : "#D99A3C"
    const alpha = (dark ? 56 : 61) * fade
    return Array.from({ length: 16 }, (_, i) => {
      const coverage = Math.max(0, Math.min(1, fraction * 16 - i))
      return ui.hex(color + Math.round(alpha * coverage).toString(16).padStart(2, "0"))
    })
  }

  function render(view) {
    reducedMotion = view.reducedMotion
    const model = selected()
    if (!status) {
      const label = connecting ? "Connecting to Syntha…" : "Open Syntha"
      return ui.row({ ...clickable, label, w: "full", px: 18, h: 38, onPress: async () => {
        if (connection) return
        const result = await process.RunAsync({ program: "/usr/bin/open", args: ["-g", "-b", "ru.kotuke.syntha"] })
        if (!result.ok) toast.Error("Syntha", "Open Syntha on this Mac.")
        if (timer) task.cancel(timer)
        timer = task.delay(1, connect)
      } }, [ui.text(label, title)])
    }
    const active = !!status.active
    const busy = !!pending || status.phase === "busy" || status.phase === "stopping"
    const external = status.phase === "external"
    const name = model ? model.name : listing ? "Loading…" : active ? "Running model" : "Choose model"
    const detail = model ? `${model.engineName} · ${model.name} ${model.variant}` : name
    const help = status.error || (external ? "External server running" : `${detail} · ${status.phase}`)
    const items = []
    if (model) items.push(logo(model, 18))
    items.push(ui.text(name, { ...title, pt: 1, pl: model ? 2 : 0, color: status.error ? "status-danger" : "text-base" }))
    items.push(ui.row({ rotate: popover.IsOpen("models") ? 180 : 0 }, [ui.icon("chevron-down", { size: 16 })]))
    const loading = !busy && status.phase === "loading"
    const controls = [ui.row({ ...clickable, key: anchor, grow: 1, minW: 0, h: 32, gap: 6, pl: 10, pr: 4,
      gradient: loading ? loadingGradient() : undefined, angle: 90,
      label: `Choose model: ${detail}${loading ? " · Loading" : ""}`, help, onPress: toggle }, items)]
    if (busy || active || model || external) {
      const action = external ? "Manage in Syntha" : `${active ? "Stop" : "Start"} ${detail}`
      const label = !busy ? action : pending === "stop" || status.phase === "stopping" ? "Stopping…" :
        pending === "start" ? "Starting…" : "Syntha is busy"
      const glyph = busy ? ui.loader({ key: "command", size: 14, w: 14, h: 14 }) :
        ui.icon(external ? "external-link" : active ? "player-stop-filled" : "player-play-filled",
          { size: active ? 14 : 16, color: "icon-strong" })
      controls.push(ui.row({ ...clickable, key: "syntha-action", w: 30, h: 30, shrink: false,
        justify: "center", label, help: label, disabled: busy,
        fill: theme.IsDark() ? ui.hex("#232323") : "surface-2",
        onPress: busy ? undefined : external ? manage : () => command(active ? "stop" : "start", active ? status.active : model.key) },
      [glyph]))
    }
    return ui.row({ w: "full", px: 8, py: 6, gap: 4, align: "center" }, controls)
  }

  ctx.AddSlot({ id: "launcher", at: "sidebar.footer", order: -100, render })
  task.spawn(connect)
})
