import assert from "node:assert/strict"
import { readFile } from "node:fs/promises"
import { test } from "node:test"
import { runInNewContext } from "node:vm"

test("the sidebar keeps the selected engine and centers pending commands in the action button", async () => {
  const source = await readFile(new URL("./gui/init.js", import.meta.url), "utf8")
  const config = { logos: { splash: ["light", "dark"], llamacpp: ["llama", "llama-dark"] } }
  const ui = {
    row: (props, children) => ({ ...props, children }),
    icon: (icon) => ({ icon }), loader: () => ({ spinner: true }),
    image: (props) => props, text: (text) => ({ text }), hex: (value) => value,
  }
  let output, render, frame, dark = false
  const client = {
    Output: { Connect(fn) { output = fn } }, Exited: { Connect() {} }, Write: () => true,
  }
  const services = {
    Process: { Spawn: () => client }, Theme: { IsDark: () => dark }, Popover: { IsOpen: () => false },
  }
  const module = {}
  runInNewContext(source.replace("/*CONFIG*/null", JSON.stringify(config)), {
    module, require: (id) => id === "@opencode/ui" ? ui : { defineWindow: (fn) => fn },
    task: { spawn: (fn) => fn(), delay() {}, wait: () => new Promise((resolve) => { frame = resolve }) },
  })
  module.exports({
    GetService: (id) => services[id], CreateSignal: () => ({ Fire() {} }), Disposing: { Connect() {} },
    AddPopover() {}, AddSlot(slot) { render = slot.render },
  })
  const reply = (action, data) => output("stdout", JSON.stringify({ action, data }) + "\n")
  const state = (phase, active = "") => ({ phase, active, selected: "a" })
  reply("status", state("stopped"))
  reply("list", [{ key: "a", engine: "splash", name: "Qwen" }, { key: "b", engine: "llamacpp", name: "Gemma" }])
  function button(logo, glyph) {
    const row = render({ reducedMotion: false }).children
    assert.equal(row.length, 2)
    assert.equal(row[0].children[0].src, logo)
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
  const idle = render({ reducedMotion: false }).children[0]
  play.onPress()
  assert.equal(button("light").key, play.key)
  reply("start", state("loading", "a"))
  button("light", "player-stop-filled")
  const fill = (reducedMotion = false) => {
    const picker = render({ reducedMotion }).children[0]
    assert.deepEqual(picker.children, idle.children)
    assert.equal(picker.angle, 90)
    return picker.gradient?.filter((color) => !color.endsWith("00")).length
  }
  frame(1.2)
  await new Promise(setImmediate)
  assert.equal(fill(), 8)
  assert.equal(fill(true), 8)
  reply("status", { ...state("loading", "a"), warmup: 0 })
  assert.equal(fill(), 0)
  reply("status", { ...state("loading", "a"), warmup: 0.375 })
  assert.equal(fill(), 6)
  frame(0.6)
  await new Promise(setImmediate)
  assert.equal(fill(), 6)
  reply("status", state("ready", "a"))
  assert.equal(fill(), undefined)
  dark = true
  button("dark", "player-stop-filled").onPress()
  assert.equal(button("dark").key, play.key)
  reply("stop", state("stopping", "a"))
  button("dark")
  reply("status", state("stopped"))
  button("dark", "player-play-filled")
  reply("status", { phase: "stopped", selected: "b" })
  button("llama-dark", "player-play-filled")
})
