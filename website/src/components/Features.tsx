import { Database, GitBranch, Search, ShieldCheck } from "lucide-react";

const FEATURES = [
  {
    icon: Search,
    title: "Hybrid Semantic Search",
    description:
      "Finds relevant context by meaning via pgvector embeddings (all-MiniLM-L6-v2 or BYOK OpenAI) combined with keyword matching across every agent in a session.",
  },
  {
    icon: GitBranch,
    title: "Neo4j Knowledge Graph",
    description:
      "Automatically extracts entities and relationships from stored messages into Neo4j, returning structured facts alongside message hits.",
  },
  {
    icon: ShieldCheck,
    title: "Agent Permissions & Groups",
    description:
      "Enforces per-agent create, read, update, and delete rights on every request. Agent groups and session types govern which sessions an agent can join.",
  },
  {
    icon: Database,
    title: "Multi-Tenant & MCP Ready",
    description:
      "Strict project isolation with hashed aionis_live_ API keys, per-plan rate limits and quotas, plus an 8-tool MCP gateway over SSE or stdio.",
  },
];

export function Features() {
  return (
    <section id="features" className="scroll-mt-20 border-b border-border/80 py-14 sm:py-20">
      <div className="mx-auto max-w-6xl px-4 sm:px-6 lg:px-8">
        <div className="max-w-2xl">
          <p className="font-mono text-xs font-semibold uppercase tracking-widest text-amber-accent">
            Core Capabilities
          </p>
          <h2 className="mt-2 font-display text-3xl font-bold tracking-tight text-cream sm:text-4xl">
            Built for multi-agent coordination
          </h2>
          <p className="mt-3 text-base text-muted">
            Everything required to persist, search, and govern shared agent state in one self-hosted stack.
          </p>
        </div>

        <div className="mt-8 grid sm:mt-12 gap-6 sm:grid-cols-2 lg:grid-cols-4">
          {FEATURES.map((feature) => {
            const Icon = feature.icon;
            return (
              <div
                key={feature.title}
                className="group rounded-xl border border-border bg-surface p-6 transition-colors hover:border-amber-accent/40 hover:bg-elevated/70"
              >
                <div className="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-border bg-elevated text-amber-accent">
                  <Icon className="h-5 w-5" />
                </div>
                <h3 className="mt-4 font-display text-lg font-semibold text-cream">
                  {feature.title}
                </h3>
                <p className="mt-2 text-sm leading-relaxed text-muted">
                  {feature.description}
                </p>
              </div>
            );
          })}
        </div>
      </div>
    </section>
  );
}
