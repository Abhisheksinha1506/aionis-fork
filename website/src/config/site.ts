export const SITE = {
  name: "Aionis",
  tagline: "Shared memory for AI agents.",
  description:
    "A self-hosted memory and knowledge graph server for multi-agent systems. One agent stores what it learns; every authorized agent in the session can search it by meaning or graph facts.",
  repoUrl: "https://github.com/Abhisheksinha1506/aionis-fork",
  issuesUrl: "https://github.com/Abhisheksinha1506/aionis-fork/issues",
  contributingUrl:
    "https://github.com/Abhisheksinha1506/aionis-fork/blob/main/CONTRIBUTING.md",
  licenseUrl:
    "https://github.com/Abhisheksinha1506/aionis-fork/blob/main/LICENSE",
  docsUrl:
    "https://github.com/Abhisheksinha1506/aionis-fork#api-reference",
  contactEmail: "contact@aionis.dev",
  licenseName: "AGPL-3.0 License",
  installCommand:
    "git clone https://github.com/Abhisheksinha1506/aionis-fork.git aionis && cd aionis && docker compose up -d",
} as const;
