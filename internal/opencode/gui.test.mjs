import assert from "node:assert/strict"
import { readFile } from "node:fs/promises"
import { test } from "node:test"
import { runInNewContext } from "node:vm"

test("the Splash sidebar runs the helper over stdio and shows model loading progress", async () => {
  const source = await readFile(new URL("./gui/init.js", import.meta.url), "utf8")
  const config = { helper: "/Library/Application Support/Splash/helper", logos: { splash: ["light", "dark"] },
    brands: { qwen: ["black", "white"], meta: ["meta-black", "meta-white"] } }
  const loaded = [], released = []
  const ui = {
    col: (props, children) => ({ ...props, children }),
    frame: (props, children) => ({ ...props, children }),
    box: (props) => props,
    row: (props, children) => ({ ...props, children }),
    icon: (icon) => ({ icon }), loader: () => ({ spinner: true }),
    image: (props) => props, text: (text) => ({ text }), hex: (value) => value,
  }
  let output, render, menu, dispose, dark = false
  const requests = []
  const client = {
    Output: { Connect(fn) { output = fn } }, Exited: { Connect() {} },
    Write(line) {
      assert.ok(line.endsWith("\n"))
      requests.push(JSON.parse(line))
      return true
    },
  }
  const services = {
    Images: { FromSvg(svg) { loaded.push(svg); return svg }, Release(id) { released.push(id) } },
    Process: { Spawn(options) {
      assert.equal(options.program, config.helper)
      assert.equal(options.args?.length ?? 0, 0)
      assert.equal(options.keepStdin, true)
      assert.equal(options.stdin, '{"action":"status"}\n')
      return client
    } },
    Theme: { IsDark: () => dark }, Popover: { IsOpen: () => false, Close() {} },
  }
  const module = {}
  runInNewContext(source.replace("/*CONFIG*/null", JSON.stringify(config)), {
    module, require: (id) => id === "@opencode/ui" ? ui : { defineWindow: (fn) => fn },
    task: { spawn: (fn) => fn(), delay() {} },
  })
  module.exports({
    GetService: (id) => services[id], CreateSignal: () => ({ Fire() {} }), Disposing: { Connect(fn) { dispose = fn } },
    AddPopover(popover) { menu = popover.render }, AddSlot(slot) { render = slot.render },
  })
  const reply = (action, data) => output("stdout", JSON.stringify({ action, data }) + "\n")
  const state = (phase, active = "") => ({ phase, active, selected: "a" })
  const slotHeight = render().h
  assert.equal(slotHeight, 34)
  function checkBounds(row) {
    assert.equal(row.h, slotHeight)
    const available = row.h - (row.pt ?? 0) - (row.pb ?? 0) + Math.min(0, row.mb ?? 0)
    for (const control of row.children) {
      assert.ok(control.h <= available, `${control.key} clipped by the footer slot`)
    }
  }
  reply("status", state("stopped"))
  assert.deepEqual(requests.shift(), { action: "list" })
  reply("list", [{ key: "a", name: "Qwen 4 35B-A3B", variant: "AD-Q4_K_M" }, { key: "b", name: "Muse Glimmer 1.5 30B", variant: "4bit" }])
  assert.equal(menu().children.length, 1)
  assert.equal(menu().children[0].children.length, 2)
  const muse = menu().children[0].children[1].children
  assert.equal(muse[1].text, "Muse Glimmer 1.5 30B")
  assert.equal(muse[2].text, "4bit")
  function button(logo, glyph) {
    const footer = render()
    checkBounds(footer)
    const row = footer.children
    assert.equal(row.length, 2)
    const icon = row[0].children[1].children[0]
    assert.equal(icon.image, logo)
    assert.equal(icon.w, 16)
    assert.equal(icon.h, 16)
    const action = row.at(-1)
    assert.equal(action.w, 30)
    assert.equal(action.h, 30)
    assert.equal(action.align, "center")
    assert.equal(action.justify, "center")
    if (glyph) assert.equal(action.children[0].icon, glyph)
    else {
      assert.equal(row.length, 2)
      assert.ok(action.children[0].spinner)
      assert.ok(action.disabled)
      assert.equal(action.onPress, undefined)
    }
    return action
  }
  const play = button("black", "player-play-filled")
  assert.equal(render().children[0].h, 32)
  const idle = render().children[0].children[1]
  assert.equal(render().px ?? 0, 0)
  assert.equal(idle.px, 8)
  assert.equal(idle.gap, 8)
  assert.equal(render().children[0].fill, undefined)
  play.onPress()
  assert.deepEqual(requests.shift(), { action: "start", key: "a" })
  const trackColor = render().children[0].fill
  assert.ok(trackColor)
  assert.equal(button("black").key, play.key)
  reply("start", state("loading", "a"))
  assert.equal(render().children[0].fill, trackColor)
  button("black", "player-stop-filled")
  const fill = () => {
    const [track, content] = render().children[0].children
    assert.deepEqual(content.children.slice(0, 2), idle.children.slice(0, 2))
    assert.equal(track.h, 0)
    return track.children[0]?.w
  }
  assert.equal(fill(), undefined)
  assert.ok(render().children[0].children[1].children[2].spinner)
  reply("status", { ...state("loading", "a"), warmup: 0 })
  assert.equal(fill(), undefined)
  reply("status", { ...state("loading", "a"), warmup: 0.375 })
  assert.equal(fill(), "37.5%")
  assert.deepEqual(render().children[0].children[1], idle)
  reply("status", { ...state("loading", "a"), warmup: 1 })
  assert.equal(fill(), "100%")
  reply("status", state("ready", "a"))
  assert.equal(render().children[0].fill, undefined)
  assert.equal(fill(), undefined)
  dark = true
  button("white", "player-stop-filled").onPress()
  assert.deepEqual(requests.at(-1), { action: "stop", key: "a" })
  assert.equal(button("white").key, play.key)
  reply("stop", state("stopping", "a"))
  button("white")
  reply("status", state("stopped"))
  button("white", "player-play-filled")
  menu().children[0].children[1].onPress()
  const next = button("meta-white", "player-play-filled")
  assert.equal(next.label, "Start Splash · Muse Glimmer 1.5 30B 4bit")
  dark = false
  button("meta-black", "player-play-filled")
  next.onPress()
  assert.deepEqual(requests.at(-1), { action: "start", key: "b" })
  reply("start", state("stopped"))
  reply("list", [{ key: "a", name: "Delphi", variant: "" }])
  assert.equal(render().children[0].children[1].children[0].src, "light")
  assert.deepEqual(loaded, ["black", "white", "meta-white", "meta-black"])
  dispose()
  assert.deepEqual(released, loaded)
  assert.deepEqual(requests.at(-1), { action: "detach" })
})
