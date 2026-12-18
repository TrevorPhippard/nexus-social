import { GraphQLClient } from "graphql-request";

const GATEWAY_URL =
  process.env.NEXT_PUBLIC_GRAPHQL_URL || "http://localhost:8080/query";

let inMemoryAccessToken: string | null = null;

export function setAccessToken(token: string | null): void {
  inMemoryAccessToken = token;
  if (typeof window !== "undefined") {
    if (token) {
      window.localStorage.setItem("nexus_access_token", token);
      document.cookie = `nexus_access_token=${encodeURIComponent(token)}; Path=/; SameSite=Lax; Max-Age=900`;
    } else {
      window.localStorage.removeItem("nexus_access_token");
      document.cookie = "nexus_access_token=; Path=/; SameSite=Lax; Max-Age=0";
    }
  }
}

export function getAccessToken(): string | null {
  if (inMemoryAccessToken) return inMemoryAccessToken;
  if (typeof window !== "undefined") {
    const stored = window.localStorage.getItem("nexus_access_token");
    if (stored) {
      inMemoryAccessToken = stored;
      return stored;
    }
  }
  return null;
}

export function createGraphQLClient(): GraphQLClient {
  const headers: Record<string, string> = {};
  const token = getAccessToken();
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }
  return new GraphQLClient(GATEWAY_URL, {
    headers,
    credentials: "include",
  });
}

export function gqlFetcher<TData, TVariables>(
  query: string,
  variables?: TVariables,
  requestHeaders?: HeadersInit
): () => Promise<TData> {
  return async () => {
    const client = createGraphQLClient();
    return client.request<TData>(query, variables as Record<string, unknown>, requestHeaders);
  };
}

export async function rawGraphQL<TData>(
  query: string,
  variables?: Record<string, unknown>
): Promise<TData> {
  const client = createGraphQLClient();
  return client.request<TData>(query, variables);
}
