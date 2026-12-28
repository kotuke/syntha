import assert from "node:assert/strict"
import { once } from "node:events"
import { readFile, mkdtemp, rm } from "node:fs/promises"
import { createServer } from "node:http"
import { createServer as bridge } from "node:net"
import { test } from "node:test"
import { setTimeout as delay } from "node:timers/promises"

test("publish the serving model, replace it on switch and withdraw on stop or disconnect", async (t) => {
  // Keep the Unix socket path short on macOS runners.
  const dir = await mkdtemp("./catalog-")
  t.after(() => rm(dir, { recursive: true, force: true }))
  const path = `${dir}/control.sock`
  let state = { phase: "loading", active: "a".repeat(64) }
  const control = bridge((client) => {
    client.once("data", (request) => {
      assert.deepEqual(JSON.parse(request), { action: "status" })
      client.end(JSON.stringify({ action: "status", data: state }) + "\n")
    })
  }).listen(path)
  await once(control, "listening")
  t.after(() => control.close())

  const requests = []
  const api = createServer((req, res) => {
    requests.push(req.url)
    assert.equal(req.headers.authorization, undefined)
    assert.equal(req.url, "/v1/models")
    res.end(JSON.stringify({ data: [state.endpoint.name === "Gemma 3"
      ? { id: "Alias", max_model_len: 8192, tools: false }
      : { id: "org/Qwen4-GGUF:Q4", context_length: 65536, vision: true, reasoning: { efforts: ["low", "high"] } }] }))
  }).listen(0, "127.0.0.1")
  await once(api, "listening")
  t.after(() => api.close())
  const port = api.address().port

  // Load the same ES module that the installer hands to OpenCode.
  const source = (await readFile(new URL("./server.mjs", import.meta.url), "utf8"))
    .replace("/*SOCKET*/null", JSON.stringify(path))
  const { default: plugin } = await import(`data:text/javascript,${encodeURIComponent(source)}`)
  let transform, reloads = 0
  const dispose = await plugin.setup({ provider: {
    transform(fn) { transform = fn },
    reload() { reloads++ },
  } })
  t.after(dispose)
  function catalog(existing) {
    const entries = []
    transform({
      get() { return existing },
      update(id, fn) {
        const provider = { id }
        fn(provider)
        entries.push(provider)
      },
      models: { update(id, key, fn) {
        assert.equal(id, entries[0].id)
        entries[0].model = { id: key }
        fn(entries[0].model)
      } },
    })
    return entries
  }
  async function changed(n) {
    for (let i = 0; i < 100 && reloads < n; i++) await delay(50)
    assert.equal(reloads, n)
  }
  assert.deepEqual(catalog(), [])
  state.endpoint = { engine: "splash", port, generation: 1, name: "Qwen 4" }
  await changed(1)
  const [first] = catalog()
  assert.equal(plugin.id, "splash")
  assert.equal(first.id, "splash-local")
  assert.equal(first.name, "Splash")
  assert.equal(first.settings.baseURL, `http://127.0.0.1:${port}/v1`)
  assert.equal(first.model.name, "Qwen 4")
  assert.equal(first.model.id, "splash-aaaaaaaaaaaaaaaa")
  assert.equal(first.model.family, "qwen")
  assert.equal(first.model.modelID, "org/Qwen4-GGUF:Q4")
  assert.equal(first.model.limit.context, 65536)
  assert.deepEqual(first.model.capabilities.input, ["text", "image"])
  assert.deepEqual(first.model.variants.map((v) => v.id), ["low", "high"])
  assert.deepEqual(catalog({ name: "User provider" }), [])
  state = { active: "b".repeat(64), endpoint: { engine: "splash", port, generation: 2, name: "Gemma 3" } }
  await changed(2)
  const [next] = catalog()
  assert.notEqual(next.model.id, first.model.id)
  assert.equal(next.model.id, "splash-bbbbbbbbbbbbbbbb")
  assert.equal(next.model.family, "gemma")
  assert.equal(next.model.modelID, "Alias")
  assert.equal(next.model.limit.context, 8192)
  assert.equal(next.model.capabilities.tools, false)
  state = { phase: "stopped" }
  await changed(3)
  assert.deepEqual(catalog(), [])
  state = { active: "a".repeat(64), endpoint: { engine: "splash", port, generation: 3, name: "Qwen 4" } }
  await changed(4)
  assert.equal(catalog()[0].model.id, first.model.id)
  for (const [name, family] of [
    ["Meta-Llama-3.1", "llama"], ["DeepSeek-R1-Distill-Llama", "deepseek"],
    ["Muse Glimmer 1.5 30B", "llama-muse-glimmer"], ["Mistral 5 Nano", "mistral"],
  ]) {
    state.endpoint.name = name
    await changed(reloads + 1)
    assert.equal(catalog()[0].model.family, family)
    assert.equal(catalog()[0].model.id, first.model.id)
    assert.equal(catalog()[0].model.modelID, first.model.modelID)
  }
  control.close()
  await changed(9)
  assert.deepEqual(catalog(), [])
  assert.deepEqual(requests, Array(7).fill("/v1/models"))
})
