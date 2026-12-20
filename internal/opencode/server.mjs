import { createConnection } from "node:net"

// The server part runs once per OpenCode location, independently of windows.
// Keep a distinct ID from the `syntha` provider used by terminal launches.
const socket = /*SOCKET*/null
const providerID = "syntha-local"

function status(path) {
  return new Promise((resolve) => {
    const client = createConnection(path)
    let line = ""
    client.setEncoding("utf8")
    client.setTimeout(1500, () => client.destroy())
    client.on("error", () => client.destroy())
    client.on("close", () => resolve(null))
    client.on("connect", () => client.write('{"action":"status"}\n'))
    client.on("data", (chunk) => {
      line += chunk
      if (line.length > 65536) return client.destroy()
      if (!line.includes("\n")) return
      client.destroy()
      try {
        const { data } = JSON.parse(line)
        if (data?.active && data.endpoint) resolve({ key: data.active, ...data.endpoint })
      } catch {
        // An invalid or interrupted reply withdraws our provider.
      }
    })
  })
}

// Desktop infers the maker from the catalog ID, not the display name.
// Keep only the first known family (e.g. DeepSeek distilled from Llama).
// Never copy a filename, repository or arbitrary alias into the catalog ID.
function catalogID(engine, key, name) {
  const family = name.match(/(?:^|[^a-z0-9])(qwen|llama|gemma|deepseek)(?![a-z])/i)?.[1]
  const id = `${engine}-${key.slice(0, 16)}`
  return family ? `${id}-${family.toLowerCase()}` : id
}

async function discover(endpoint) {
  const { port, engine, name, key, requiresKey } = endpoint
  if (!Number.isInteger(port) || port < 1 || port > 65535 || !name || !/^[a-f0-9]{64}$/.test(key)) return
  if (engine !== "splash" && engine !== "llamacpp") return
  const apiKey = requiresKey ? process.env.SYNTHA_API_KEY : ""
  if (requiresKey && !apiKey) return
  const base = `http://127.0.0.1:${port}`
  const splash = engine === "splash"
  const response = await fetch(base + (splash ? "/v1/models" : "/props"), {
    headers: apiKey ? { Authorization: `Bearer ${apiKey}` } : {},
    redirect: "error",
    signal: AbortSignal.timeout(2000),
  })
  if (!response.ok) return
  const doc = await response.json()
  const info = splash ? doc.data?.[0] : doc
  if (!info) return
  const modelID = splash ? info.id : info.model_alias
  const context = splash ? info.context_length ?? info.max_model_len : info.default_generation_settings?.n_ctx
  if (typeof modelID !== "string" || !modelID || modelID.startsWith("/") || !Number.isSafeInteger(context) || context < 2) return
  const vision = splash ? info.vision || info.input_modalities?.includes("image") : info.modalities?.vision
  const caps = info.chat_template_caps
  const efforts = splash ? info.reasoning?.efforts : caps?.supports_reasoning_effort ? ["low", "medium", "high"] : []
  const variants = Array.isArray(efforts) ? efforts.filter((id) => typeof id === "string" && id)
    .map((id) => ({ id, settings: { reasoningEffort: id } })) : []
  const output = Math.min(32768, Math.max(1, Math.floor(context / 4)))
  return {
    id: catalogID(engine, key, name),
    settings: { provider: providerID, baseURL: `${base}/v1`, apiKey },
    model: {
      name, modelID, variants,
      capabilities: {
        tools: splash ? info.tools !== false : !!caps?.supports_tools && caps.supports_tool_calls !== false,
        input: vision ? ["text", "image"] : ["text"], output: ["text"],
      },
      compatibility: { reasoningField: "reasoning_content", maxTokensField: "max_tokens" },
      limit: { context, input: context - output, output },
    },
  }
}

// Plugin.define is an identity function; a plain ESM export needs no npm
// install or network access when Syntha updates the local package.
export default {
  id: "syntha",
  async setup(ctx) {
    let current, identity, timer
    let closed = false
    let pending = false
    async function read() {
      const endpoint = await status(socket)
      const next = JSON.stringify(endpoint)
      if (closed || next === identity) return false
      let result = endpoint && await discover(endpoint).catch(() => null)
      if (closed) return false
      // A slow metadata request may have raced a stop or a switch.
      if (result && JSON.stringify(await status(socket)) !== next) result = null
      identity = endpoint && !result ? undefined : next
      const changed = !!result || !!current
      current = result
      return changed
    }
    await read()
    await ctx.provider.transform((providers) => {
      if (!current || providers.get(providerID)) return
      providers.update(providerID, (p) => {
        p.name = "Syntha"
        p.activation = "enabled"
        p.package = "@opencode/ai/providers/openai-compatible"
        p.settings = { ...current.settings }
        p.integrationID = undefined
      })
      providers.models.update(providerID, current.id, (model) => Object.assign(model, structuredClone(current.model)))
    })
    async function refresh() {
      try {
        if (await read()) pending = true
        if (!closed && pending) {
          await ctx.provider.reload()
          pending = false
        }
      } catch {
        // Keep a failed reload pending even if the next snapshot is identical.
      } finally {
        if (!closed) timer = setTimeout(refresh, 2000)
      }
    }
    timer = setTimeout(refresh, 2000)
    return () => {
      closed = true
      clearTimeout(timer)
    }
  },
}
