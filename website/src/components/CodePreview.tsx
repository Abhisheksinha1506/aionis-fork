import { useState } from "react";
import { Check, Copy } from "lucide-react";

interface CodeTab {
  id: string;
  label: string;
  filename: string;
  lines: Array<{ tokens: Array<{ text: string; cls: string }> }>;
  raw: string;
}

const TABS: CodeTab[] = [
  {
    id: "python",
    label: "Python SDK",
    filename: "quickstart.py",
    raw: `from aionis import AionisClient

client = AionisClient(
    api_key="aionis_live_YOUR_KEY",
    base_url="http://localhost:8080",
    agent_id="researcher",
    user_id="user-1",
)

client.add_memory("session-1", [
    {"role": "user", "content": "Acme signed a Q4 contract."}
])

results = client.search_memory("session-1", "Acme contract")
print(results["messages"], results["facts"])`,
    lines: [
      {
        tokens: [
          { text: "from ", cls: "text-amber-accent" },
          { text: "aionis ", cls: "text-cream" },
          { text: "import ", cls: "text-amber-accent" },
          { text: "AionisClient", cls: "text-teal-accent" },
        ],
      },
      { tokens: [] },
      {
        tokens: [
          { text: "client = ", cls: "text-cream" },
          { text: "AionisClient", cls: "text-teal-accent" },
          { text: "(", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "    api_key=", cls: "text-muted" },
          { text: '"aionis_live_YOUR_KEY"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "    base_url=", cls: "text-muted" },
          { text: '"http://localhost:8080"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "    agent_id=", cls: "text-muted" },
          { text: '"researcher"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "    user_id=", cls: "text-muted" },
          { text: '"user-1"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      { tokens: [{ text: ")", cls: "text-muted" }] },
      { tokens: [] },
      {
        tokens: [
          { text: "client.", cls: "text-cream" },
          { text: "add_memory", cls: "text-teal-accent" },
          { text: "(", cls: "text-muted" },
          { text: '"session-1"', cls: "text-emerald-300" },
          { text: ", [", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: '    {"role": ', cls: "text-muted" },
          { text: '"user"', cls: "text-emerald-300" },
          { text: ', "content": ', cls: "text-muted" },
          { text: '"Acme signed a Q4 contract."', cls: "text-emerald-300" },
          { text: "}", cls: "text-muted" },
        ],
      },
      { tokens: [{ text: "])", cls: "text-muted" }] },
      { tokens: [] },
      {
        tokens: [
          { text: "results = client.", cls: "text-cream" },
          { text: "search_memory", cls: "text-teal-accent" },
          { text: "(", cls: "text-muted" },
          { text: '"session-1"', cls: "text-emerald-300" },
          { text: ", ", cls: "text-muted" },
          { text: '"Acme contract"', cls: "text-emerald-300" },
          { text: ")", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "print", cls: "text-amber-accent" },
          { text: "(results[", cls: "text-cream" },
          { text: '"messages"', cls: "text-emerald-300" },
          { text: "], results[", cls: "text-cream" },
          { text: '"facts"', cls: "text-emerald-300" },
          { text: "])", cls: "text-cream" },
        ],
      },
    ],
  },
  {
    id: "typescript",
    label: "TypeScript SDK",
    filename: "quickstart.ts",
    raw: `import { Aionis } from "aionis-client";

const aionis = new Aionis({
  apiKey: "aionis_live_YOUR_KEY",
  baseUrl: "http://localhost:8080",
  agentId: "researcher",
  userId: "user-1",
});

await aionis.addMemory("session-1", [
  { role: "user", content: "Acme signed a Q4 contract." },
]);

const results = await aionis.searchMemory("session-1", "Acme contract");
console.log(results.messages, results.facts);`,
    lines: [
      {
        tokens: [
          { text: "import ", cls: "text-amber-accent" },
          { text: "{ Aionis } ", cls: "text-teal-accent" },
          { text: "from ", cls: "text-amber-accent" },
          { text: '"aionis-client"', cls: "text-emerald-300" },
          { text: ";", cls: "text-muted" },
        ],
      },
      { tokens: [] },
      {
        tokens: [
          { text: "const ", cls: "text-amber-accent" },
          { text: "aionis = ", cls: "text-cream" },
          { text: "new ", cls: "text-amber-accent" },
          { text: "Aionis", cls: "text-teal-accent" },
          { text: "({", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "  apiKey: ", cls: "text-muted" },
          { text: '"aionis_live_YOUR_KEY"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "  baseUrl: ", cls: "text-muted" },
          { text: '"http://localhost:8080"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "  agentId: ", cls: "text-muted" },
          { text: '"researcher"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "  userId: ", cls: "text-muted" },
          { text: '"user-1"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      { tokens: [{ text: "});", cls: "text-muted" }] },
      { tokens: [] },
      {
        tokens: [
          { text: "await ", cls: "text-amber-accent" },
          { text: "aionis.", cls: "text-cream" },
          { text: "addMemory", cls: "text-teal-accent" },
          { text: "(", cls: "text-muted" },
          { text: '"session-1"', cls: "text-emerald-300" },
          { text: ", [", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "  { role: ", cls: "text-muted" },
          { text: '"user"', cls: "text-emerald-300" },
          { text: ", content: ", cls: "text-muted" },
          { text: '"Acme signed a Q4 contract."', cls: "text-emerald-300" },
          { text: " },", cls: "text-muted" },
        ],
      },
      { tokens: [{ text: "]);", cls: "text-muted" }] },
      { tokens: [] },
      {
        tokens: [
          { text: "const ", cls: "text-amber-accent" },
          { text: "results = ", cls: "text-cream" },
          { text: "await ", cls: "text-amber-accent" },
          { text: "aionis.", cls: "text-cream" },
          { text: "searchMemory", cls: "text-teal-accent" },
          { text: "(", cls: "text-muted" },
          { text: '"session-1"', cls: "text-emerald-300" },
          { text: ", ", cls: "text-muted" },
          { text: '"Acme contract"', cls: "text-emerald-300" },
          { text: ");", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: "console.log", cls: "text-cream" },
          { text: "(results.messages, results.facts);", cls: "text-muted" },
        ],
      },
    ],
  },
  {
    id: "mcp",
    label: "MCP Gateway",
    filename: "mcp.json",
    raw: `{
  "mcpServers": {
    "aionis": {
      "url": "http://localhost:8092/sse",
      "headers": {
        "Authorization": "Bearer aionis_live_YOUR_KEY"
      }
    }
  }
}`,
    lines: [
      { tokens: [{ text: "{", cls: "text-muted" }] },
      {
        tokens: [
          { text: '  "mcpServers"', cls: "text-teal-accent" },
          { text: ": {", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: '    "aionis"', cls: "text-teal-accent" },
          { text: ": {", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: '      "url"', cls: "text-teal-accent" },
          { text: ": ", cls: "text-muted" },
          { text: '"http://localhost:8092/sse"', cls: "text-emerald-300" },
          { text: ",", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: '      "headers"', cls: "text-teal-accent" },
          { text: ": {", cls: "text-muted" },
        ],
      },
      {
        tokens: [
          { text: '        "Authorization"', cls: "text-teal-accent" },
          { text: ": ", cls: "text-muted" },
          { text: '"Bearer aionis_live_YOUR_KEY"', cls: "text-emerald-300" },
        ],
      },
      { tokens: [{ text: "      }", cls: "text-muted" }] },
      { tokens: [{ text: "    }", cls: "text-muted" }] },
      { tokens: [{ text: "  }", cls: "text-muted" }] },
      { tokens: [{ text: "}", cls: "text-muted" }] },
    ],
  },
];

export function CodePreview() {
  const [activeId, setActiveId] = useState<string>(TABS[0].id);
  const [copied, setCopied] = useState(false);

  const activeTab = TABS.find((t) => t.id === activeId) ?? TABS[0];

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(activeTab.raw);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      setCopied(false);
    }
  };

  return (
    <section
      id="quickstart"
      className="scroll-mt-20 border-b border-border/80 bg-surface/40 py-14 sm:py-20"
    >
      <div className="mx-auto max-w-6xl px-4 sm:px-6 lg:px-8">
        <div className="grid grid-cols-1 items-start gap-10 lg:grid-cols-12">
          <div className="lg:col-span-5">
            <p className="font-mono text-xs font-semibold uppercase tracking-widest text-amber-accent">
              Quick Start
            </p>
            <h2 className="mt-2 font-display text-3xl font-bold tracking-tight text-cream sm:text-4xl">
              Connect any agent in minutes
            </h2>
            <p className="mt-4 text-base leading-relaxed text-muted">
              Use the native Python or TypeScript SDKs, or point any MCP-compatible client directly at the SSE gateway on port{" "}
              <code className="rounded bg-elevated px-1.5 py-0.5 font-mono text-xs text-cream">
                8092
              </code>
              .
            </p>

            <ol className="mt-6 space-y-3 text-sm text-muted">
              <li className="flex gap-3">
                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-border bg-elevated font-mono text-xs text-amber-accent">
                  1
                </span>
                <span>
                  Boot PostgreSQL + pgvector, Neo4j, and the Aionis server with{" "}
                  <code className="font-mono text-cream/90">docker compose up -d</code>.
                </span>
              </li>
              <li className="flex gap-3">
                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-border bg-elevated font-mono text-xs text-amber-accent">
                  2
                </span>
                <span>
                  Create a project via{" "}
                  <code className="font-mono text-cream/90">/control/v1/signup</code>{" "}
                  to receive your scoped API key.
                </span>
              </li>
              <li className="flex gap-3">
                <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-border bg-elevated font-mono text-xs text-amber-accent">
                  3
                </span>
                <span>
                  Store memories from one agent and query them semantically from any authorized collaborator.
                </span>
              </li>
            </ol>
          </div>

          <div className="lg:col-span-7">
            <div className="overflow-hidden rounded-xl border border-border bg-canvas shadow-2xl">
              <div className="flex items-center justify-between gap-2 border-b border-border bg-surface px-3 py-2.5 sm:px-4">
                <div className="flex min-w-0 items-center gap-1 overflow-x-auto sm:gap-1.5">
                  {TABS.map((tab) => {
                    const isActive = tab.id === activeTab.id;
                    return (
                      <button
                        key={tab.id}
                        type="button"
                        onClick={() => setActiveId(tab.id)}
                        className={`shrink-0 whitespace-nowrap rounded-md px-2 py-2 text-xs sm:px-3 font-medium transition-colors ${
                          isActive
                            ? "bg-elevated text-amber-accent"
                            : "text-muted hover:text-cream"
                        }`}
                      >
                        {tab.label}
                      </button>
                    );
                  })}
                </div>

                <div className="flex shrink-0 items-center gap-3">
                  <span className="hidden font-mono text-xs text-muted sm:inline">
                    {activeTab.filename}
                  </span>
                  <button
                    type="button"
                    onClick={handleCopy}
                    aria-label="Copy code snippet"
                    className="inline-flex items-center gap-1.5 rounded-md border border-border bg-elevated px-2.5 py-2 text-xs font-medium text-muted transition-colors hover:text-cream"
                  >
                    {copied ? (
                      <>
                        <Check className="h-3.5 w-3.5 text-teal-accent" />
                        <span className="hidden text-teal-accent sm:inline">Copied</span>
                      </>
                    ) : (
                      <>
                        <Copy className="h-3.5 w-3.5" />
                        <span className="hidden sm:inline">Copy</span>
                      </>
                    )}
                  </button>
                </div>
              </div>

              <pre className="overflow-x-auto p-4 sm:p-5 font-mono text-xs leading-6 sm:text-sm">
                <code>
                  {activeTab.lines.map((line, idx) => (
                    <div key={idx} className="table-row">
                      <span className="table-cell select-none pr-4 text-right text-muted/40">
                        {idx + 1}
                      </span>
                      <span className="table-cell">
                        {line.tokens.length === 0 ? (
                          "\n"
                        ) : (
                          line.tokens.map((tok, tIdx) => (
                            <span key={tIdx} className={tok.cls}>
                              {tok.text}
                            </span>
                          ))
                        )}
                      </span>
                    </div>
                  ))}
                </code>
              </pre>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
