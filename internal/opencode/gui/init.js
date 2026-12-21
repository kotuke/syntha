const plugin = require("@opencode/plugin")
const ui = require("@opencode/ui")

// The installer embeds the artwork so model selection works offline.
const config = /*CONFIG*/null

function modelBrand(name) {
  // Use the first family in names such as DeepSeek-R1-Distill-Qwen.
  const match = name.match(/(?:^|[^a-z0-9])(muse[ _-]+glimmer|llama|qwen|gemma|deepseek|mistral|phi)(?![a-z])/i)
  if (!match) return
  const family = match[1].toLowerCase()
  if (family === "llama" || family.startsWith("muse")) return "meta"
  return family === "phi" ? "microsoft" : family
}

module.exports = plugin.defineWindow((ctx) => {
  const process = ctx.GetService("Process")
  const popover = ctx.GetService("Popover")
  const theme = ctx.GetService("Theme")
  const images = ctx.GetService("Images")
  const artwork = new Map()
  const toast = ctx.GetService("Toast")
  const redraw = ctx.CreateSignal()
  const anchor = "splash-picker"
  let connection, timer, watchdog
  let disposed = false
  let status = null
  let models = []
  let choice = ""
  let pending = ""
  let listing = false

  function modelIcon(model) {
    const brand = modelBrand(model.name)
    const mode = theme.IsDark() ? 1 : 0
    const svg = config.brands[brand]?.[mode]
    if (svg) {
      if (!artwork.has(svg)) artwork.set(svg, images.FromSvg(svg))
      const image = artwork.get(svg)
      if (image != null) return ui.image({ image, w: 18, h: 18 })
    }
    return ui.image({ src: config.logos.splash[mode], w: 18, h: 18, radius: 4 })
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
      toast.Error("Splash", error)
      if (action !== "list") refresh()
    }
    if (action === "status" || action === "start" || action === "stop") {
      if (action === "status" && watchdog) {
        task.cancel(watchdog)
        watchdog = null
      }
      if (data) {
        if (data.error && (!status || status.error !== data.error)) toast.Error("Splash", data.error)
        if (!status || status.selected !== data.selected || status.active !== data.active) {
          choice = ""
          refresh()
        }
        status = data
      }
      if (action === "status") {
        timer = task.delay(data && data.phase === "loading" ? 0.2 : 2, () => send("status"))
      }
    }
    redraw.Fire()
  }

  // One supervised local client per window. Never invoke a shell or put
  // a model name, user input or credentials on the command line.
  function connect() {
    if (disposed || connection) return
    // Write isn't available until the asynchronous spawn has completed.
    const client = process.Spawn({ program: config.helper, args: [],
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
    // The first client may still be serving another window.
    if (connection) connection.Write('{"action":"detach"}\n')
    for (const image of artwork.values()) if (image != null) images.Release(image)
  })

  function choose(model) {
    popover.Close()
    if (status && status.active && status.active !== model.key) {
      toast.Info("Splash", "Stop the running model before switching.")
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
  // OpenCode 2.6.6 inserts 8 px between footer slots. Keep 4 px below
  // the 32 px row without shrinking its hit targets during reconnects.
  const footer = Object.freeze({ w: "full", pt: 6, mb: -4, align: "center" })

  function modelLabel(model) {
    return model.variant ? `${model.name} ${model.variant}` : model.name
  }

  ctx.AddPopover({
    id: "models", width: 264,
    render() {
      const current = selected()
      const rows = []
      for (const model of models) {
        const checked = current && current.key === model.key
        const label = modelLabel(model)
        rows.push(ui.row({ ...clickable, w: "full", h: 32, px: 9, gap: 6, key: model.key, label,
          fill: checked ? "surface-selected" : undefined, onPress: () => choose(model) }, [
          checked ? ui.icon("check", { size: 15 }) : ui.box({ w: 15 }),
          ui.text(model.name, { ...title, grow: 1 }),
          ui.text(model.variant || "", { size: 12, color: "text-weak", noWrap: true, truncate: true, maxW: 96 }),
        ]))
      }
      if (!rows.length) rows.push(ui.text(listing ? "Loading…" : "No installed models", { size: 13, pad: 9 }))
      return ui.frame({ direction: "col", w: 264, pad: 4, radius: 10, fill: "surface-1",
        border: "border-base", borderWidth: 1 }, [
        ui.frame({ direction: "col", w: "full", maxH: 320, scrollY: true, gap: 1, role: "list", focusGroup: true }, rows),
      ])
    },
  })

  function toggle() {
    if (!popover.IsOpen("models")) refresh()
    popover.Toggle({ id: "models", anchorKey: anchor, side: "top", align: "start", gap: 8 })
    redraw.Fire()
  }

  function render() {
    const model = selected()
    if (!status) {
      const label = connection ? "Connecting to Splash…" : "Splash unavailable. Retrying…"
      return ui.row({ ...footer, px: 18, h: 38 }, [ui.text(label, title)])
    }
    const active = !!status.active
    const busy = !!pending || status.phase === "busy" || status.phase === "stopping"
    const external = status.phase === "external"
    const name = model ? model.name : listing ? "Loading…" : active ? "Running model" : "Choose model"
    const detail = model ? `Splash · ${modelLabel(model)}` : name
    const help = status.error || (external ? "External server running" : `${detail} · ${status.phase}`)
    const items = []
    if (model) items.push(modelIcon(model))
    items.push(ui.text(name, { ...title, pt: 1, pl: model ? 2 : 0, color: status.error ? "status-danger" : "text-base" }))
    const loading = pending === "start" || (!busy && status.phase === "loading")
    const progress = loading && !pending ? status.warmup : null
    // Acknowledge Play before the helper replies, without inventing a
    // fraction for the time spent opening weights or starting the engine.
    const track = loading ? ui.hex(theme.IsDark() ? "#E0B4501C" : "#D99A3C1F") : undefined
    items.push(loading && !pending && progress == null ? ui.loader({ size: 14, w: 16, h: 16 }) :
      ui.row({ rotate: popover.IsOpen("models") ? 180 : 0 }, [ui.icon("chevron-down", { size: 16 })]))
    // The paint layer takes no vertical space. Its child extends down
    // behind the label, clipped only by the outer button's rounded edge.
    const controls = [ui.col({ ...clickable, key: anchor, grow: 1, minW: 0, h: 32, clip: 7,
      fill: track, hover: track || clickable.hover, press: track || clickable.press,
      label: `Choose model: ${detail}${loading ? " · Loading" : ""}`, help, onPress: toggle }, [
      ui.row({ key: "track", w: "full", h: 0, align: "start" }, [
        progress > 0 && ui.box({ w: `${progress * 100}%`, h: 32, shrink: false,
          fill: ui.hex(theme.IsDark() ? "#E0B45038" : "#D99A3C3D") }),
      ]),
      ui.row({ key: "model", w: "full", h: 32, align: "center", gap: 6, pl: 10, pr: 4 }, items),
    ])]
    if (!external && (busy || active || model)) {
      const action = `${active ? "Stop" : "Start"} ${detail}`
      const label = !busy ? action : pending === "stop" || status.phase === "stopping" ? "Stopping…" :
        pending === "start" ? "Starting…" : "Splash is busy"
      const glyph = busy ? ui.loader({ key: "command", size: 14, w: 14, h: 14 }) :
        ui.icon(active ? "player-stop-filled" : "player-play-filled",
          { size: active ? 14 : 16, color: "icon-strong" })
      controls.push(ui.row({ ...clickable, key: "splash-action", w: 30, h: 30, shrink: false,
        justify: "center", label, help: label, disabled: busy,
        fill: theme.IsDark() ? ui.hex("#232323") : "surface-2",
        onPress: busy ? undefined : () => command(active ? "stop" : "start", active ? status.active : model.key) },
      [glyph]))
    }
    return ui.row({ ...footer, px: 8, gap: 4 }, controls)
  }

  ctx.AddSlot({ id: "launcher", at: "sidebar.footer", order: -100, render })
  task.spawn(connect)
})
