"use client";

import Link from "next/link";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { LogOut, Sparkles, User as UserIcon, Home } from "lucide-react";
import { getAccessToken, rawGraphQL, setAccessToken } from "@/lib/graphql-client";
import { ME_QUERY, type User } from "@/lib/operations";

export function Navbar() {
  const queryClient = useQueryClient();
  const hasToken = typeof window !== "undefined" && Boolean(getAccessToken());

  const { data } = useQuery({
    queryKey: ["me"],
    queryFn: () => rawGraphQL<{ me: User | null }>(ME_QUERY),
    enabled: hasToken,
  });

  const me = data?.me ?? null;

  const handleLogout = () => {
    setAccessToken(null);
    queryClient.clear();
    window.location.href = "/";
  };

  return (
    <header className="sticky top-0 z-30 border-b border-slate-800/80 bg-slate-950/85 backdrop-blur">
      <div className="mx-auto flex max-w-5xl items-center justify-between px-4 py-3">
        <Link
          href="/"
          className="flex items-center gap-2 text-lg font-semibold tracking-tight text-white"
        >
          <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600 text-white">
            <Sparkles className="h-4 w-4" />
          </span>
          Nexus Social
        </Link>

        <nav className="flex items-center gap-3 text-sm">
          <Link
            href="/"
            className="flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-slate-300 transition hover:bg-slate-800 hover:text-white"
          >
            <Home className="h-4 w-4" />
            Feed
          </Link>

          {me && (
            <>
              <Link
                href={`/profile/${me.id}`}
                className="flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-slate-300 transition hover:bg-slate-800 hover:text-white"
              >
                <UserIcon className="h-4 w-4" />
                @{me.username}
              </Link>
              <button
                type="button"
                onClick={handleLogout}
                className="flex items-center gap-1.5 rounded-lg border border-slate-700 px-3 py-1.5 text-slate-300 transition hover:border-slate-500 hover:text-white"
              >
                <LogOut className="h-4 w-4" />
                Sign out
              </button>
            </>
          )}
        </nav>
      </div>
    </header>
  );
}
