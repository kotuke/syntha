import assert from "node:assert/strict"
import { readFile } from "node:fs/promises"
import { test } from "node:test"
import { runInNewContext } from "node:vm"

test("the Splash sidebar runs the helper over stdio and shows model loading progress", async () => {
  const source = await readFile(new URL("./gui/init.js", import.meta.url), "utf8")
  const config = { helper: "/Library/Application Support/Splash/helper", logos: { splash: ["light", "dark"] } }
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
  reply("status", state("stopped"))
  assert.deepEqual(requests.shift(), { action: "list" })
  reply("list", [{ key: "a", name: "Qwen", variant: "Q4" }, { key: "b", name: "Gemma", variant: "Q8" }])
  assert.equal(menu().children.length, 1)
  assert.equal(menu().children[0].children.length, 2)
  function button(logo, glyph) {
    const row = render().children
    assert.equal(row.length, 2)
    assert.equal(row[0].children[1].children[0].src, logo)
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
  const play = button("light", "player-play-filled")
  const idle = render().children[0].children[1]
  assert.equal(render().children[0].fill, undefined)
  play.onPress()
  assert.deepEqual(requests.shift(), { action: "start", key: "a" })
  const trackColor = render().children[0].fill
  assert.ok(trackColor)
  assert.equal(button("light").key, play.key)
  reply("start", state("loading", "a"))
  assert.equal(render().children[0].fill, trackColor)
  button("light", "player-stop-filled")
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
  button("dark", "player-stop-filled").onPress()
  assert.deepEqual(requests.at(-1), { action: "stop", key: "a" })
  assert.equal(button("dark").key, play.key)
  reply("stop", state("stopping", "a"))
  button("dark")
  reply("status", state("stopped"))
  button("dark", "player-play-filled")
  menu().children[0].children[1].onPress()
  const next = button("dark", "player-play-filled")
  assert.equal(next.label, "Start Splash · Gemma Q8")
  next.onPress()
  assert.deepEqual(requests.at(-1), { action: "start", key: "b" })
  dispose()
  assert.deepEqual(requests.at(-1), { action: "detach" })
})
