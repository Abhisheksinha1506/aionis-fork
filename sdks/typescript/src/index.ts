export interface Message {
  role: string;
  content: string;
  role_type?: string;
  agent_id?: string;
  session_id?: string;
  metadata?: Record<string, unknown>;
}

export interface Fact {
  uuid?: string;
  content: string;
  agent_id?: string;
  rating?: number;
  metadata?: Record<string, unknown>;
}

export interface SearchResult {
  messages: Message[];
  facts: Fact[];
  total_count: number;
  search_metadata?: Record<string, unknown>;
}

export interface UsageSummary {
  project_id: string;
  plan_tier: string;
  usage: {
    project_id: string;
    total_messages: number;
    monthly_episodes: number;
    monthly_searches: number;
    daily_messages: number;
    daily_episodes: number;
    daily_searches: number;
  };
  limits: {
    plan_tier: string;
    max_messages: number;
    max_monthly_episodes: number;
    requests_per_minute: number;
  };
  remaining: {
    messages: number;
    monthly_episodes: number;
  };
}

export interface AionisOptions {
  apiKey?: string;
  /** Address of your Aionis server, for example "http://localhost:8080". */
  baseUrl: string;
  agentId?: string;
  userId?: string;
  openaiApiKey?: string;
  timeoutMs?: number;
  fetchImpl?: typeof fetch;
}

export interface SessionScopeOptions {
  agentId?: string;
  userId?: string;
  metadata?: Record<string, unknown>;
}

export class AionisError extends Error {
  readonly statusCode?: number;
  readonly payload?: Record<string, unknown>;

  constructor(message: string, statusCode?: number, payload?: Record<string, unknown>) {
    super(message);
    this.name = "AionisError";
    this.statusCode = statusCode;
    this.payload = payload;
  }
}

export class AuthError extends AionisError {
  constructor(message: string, statusCode?: number, payload?: Record<string, unknown>) {
    super(message, statusCode, payload);
    this.name = "AuthError";
  }
}

export class QuotaExceededError extends AionisError {
  constructor(message: string, payload?: Record<string, unknown>) {
    super(message, 402, payload);
    this.name = "QuotaExceededError";
  }
}

export class RateLimitError extends AionisError {
  constructor(message: string, payload?: Record<string, unknown>) {
    super(message, 429, payload);
    this.name = "RateLimitError";
  }
}

export class Aionis {
  private readonly baseUrl: string;
  private readonly apiKey?: string;
  private readonly agentId?: string;
  private readonly userId?: string;
  private readonly openaiApiKey?: string;
  private readonly timeoutMs: number;
  private readonly fetchImpl: typeof fetch;

  /** Throws an Error without a baseUrl. */
  constructor(options: AionisOptions) {
    const baseUrl = options?.baseUrl?.trim();
    if (!baseUrl) {
      throw new Error('baseUrl is required, for example "http://localhost:8080"');
    }
    this.baseUrl = baseUrl.replace(/\/+$/, "");
    this.apiKey = options.apiKey?.trim();
    this.agentId = options.agentId;
    this.userId = options.userId;
    this.openaiApiKey = options.openaiApiKey?.trim();
    this.timeoutMs = options.timeoutMs ?? 30_000;
    this.fetchImpl = options.fetchImpl ?? globalThis.fetch;
  }

  private buildHeaders(): Record<string, string> {
    const headers: Record<string, string> = {
      "Content-Type": "application/json",
    };
    if (this.apiKey) {
      headers["Authorization"] = `Bearer ${this.apiKey}`;
    }
    if (this.openaiApiKey) {
      headers["X-OpenAI-API-Key"] = this.openaiApiKey;
    }
    return headers;
  }

  private buildQuery(opts?: SessionScopeOptions, extra?: Record<string, string | number | undefined>): string {
    const agentId = opts?.agentId ?? this.agentId;
    const userId = opts?.userId ?? this.userId;
    if (!agentId || !userId) {
      throw new Error("agentId and userId are required");
    }
    const params = new URLSearchParams({ agent_id: agentId, user_id: userId });
    if (extra) {
      for (const [k, v] of Object.entries(extra)) {
        if (v !== undefined) {
          params.set(k, String(v));
        }
      }
    }
    return params.toString();
  }

  private async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    try {
      const resp = await this.fetchImpl(`${this.baseUrl}${path}`, {
        method,
        headers: this.buildHeaders(),
        body: body !== undefined ? JSON.stringify(body) : undefined,
        signal: controller.signal,
      });

      const text = await resp.text();
      let payload: Record<string, unknown> = {};
      if (text) {
        try {
          payload = JSON.parse(text) as Record<string, unknown>;
        } catch {
          payload = { error: text };
        }
      }

      if (!resp.ok) {
        const msg = String(payload.error ?? payload.detail ?? `HTTP ${resp.status}`);
        if (resp.status === 401 || resp.status === 403) {
          throw new AuthError(msg, resp.status, payload);
        }
        if (resp.status === 402) {
          throw new QuotaExceededError(msg, payload);
        }
        if (resp.status === 429) {
          throw new RateLimitError(msg, payload);
        }
        throw new AionisError(msg, resp.status, payload);
      }

      return payload as T;
    } finally {
      clearTimeout(timer);
    }
  }

  async addMemory(
    sessionId: string,
    messages: Message[],
    opts?: SessionScopeOptions
  ): Promise<Record<string, unknown>> {
    const q = this.buildQuery(opts);
    const body: Record<string, unknown> = { messages };
    if (opts?.metadata) {
      body.metadata = opts.metadata;
    }
    return this.request("POST", `/sessions/v1/${sessionId}/memories/?${q}`, body);
  }

  async getMemory(
    sessionId: string,
    lastN = 10,
    opts?: SessionScopeOptions
  ): Promise<Record<string, unknown>> {
    const q = this.buildQuery(opts, { last_n: lastN });
    return this.request("GET", `/sessions/v1/${sessionId}/memories/?${q}`);
  }

  async searchMemory(
    sessionId: string,
    query: string,
    limit = 10,
    opts?: SessionScopeOptions
  ): Promise<SearchResult> {
    const q = this.buildQuery(opts, { query, limit });
    return this.request("GET", `/sessions/v1/${sessionId}/memories/search?${q}`);
  }

  async deleteMemory(sessionId: string, opts?: SessionScopeOptions): Promise<Record<string, unknown>> {
    const q = this.buildQuery(opts);
    return this.request("DELETE", `/sessions/v1/${sessionId}/memories/?${q}`);
  }

  async addKnowledge(
    sessionId: string,
    messages: Message[],
    opts?: SessionScopeOptions
  ): Promise<Record<string, unknown>> {
    const q = this.buildQuery(opts);
    const body: Record<string, unknown> = { messages };
    if (opts?.metadata) {
      body.metadata = opts.metadata;
    }
    return this.request("POST", `/sessions/v1/${sessionId}/knowledge/?${q}`, body);
  }

  async updateKnowledge(
    sessionId: string,
    messages: Message[],
    opts?: SessionScopeOptions
  ): Promise<Record<string, unknown>> {
    const q = this.buildQuery(opts);
    return this.request("PUT", `/sessions/v1/${sessionId}/knowledge/?${q}`, { messages });
  }

  async searchKnowledge(
    sessionId: string,
    query: string,
    limit = 10,
    opts?: SessionScopeOptions
  ): Promise<SearchResult> {
    const q = this.buildQuery(opts, { query, limit });
    return this.request("GET", `/sessions/v1/${sessionId}/knowledge/?${q}`);
  }

  async getUsage(): Promise<UsageSummary> {
    return this.request("GET", "/control/v1/usage");
  }
}
