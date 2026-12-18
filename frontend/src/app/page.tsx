"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ImagePlus, UserCheck, UserPlus, Loader2 } from "lucide-react";
import { getAccessToken, rawGraphQL, setAccessToken } from "@/lib/graphql-client";
import {
  ACCEPT_FRIEND_REQUEST_MUTATION,
  ADD_COMMENT_MUTATION,
  CREATE_POST_MUTATION,
  FEED_QUERY,
  FOLLOW_USER_MUTATION,
  FRIENDS_LIST_QUERY,
  LIKE_POST_MUTATION,
  LOGIN_MUTATION,
  ME_QUERY,
  PENDING_REQUESTS_QUERY,
  REGISTER_MUTATION,
  UPLOAD_PHOTO_URL_MUTATION,
  type AuthPayload,
  type FeedConnection,
  type FriendConnection,
  type PresignedUpload,
  type User,
} from "@/lib/operations";
import { PostCard } from "@/components/PostCard";

export default function HomePage() {
  const queryClient = useQueryClient();
  const [hasToken, setHasToken] = useState(false);

  useEffect(() => {
    setHasToken(Boolean(getAccessToken()));
  }, []);

  const [mode, setMode] = useState<"login" | "register">("login");
  const [email, setEmail] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [authError, setAuthError] = useState<string | null>(null);

  const [postContent, setPostContent] = useState("");
  const [mediaFile, setMediaFile] = useState<File | null>(null);
  const [postError, setPostError] = useState<string | null>(null);
  const [followIdInput, setFollowIdInput] = useState("");

  const meQuery = useQuery({
    queryKey: ["me"],
    queryFn: () => rawGraphQL<{ me: User | null }>(ME_QUERY),
    enabled: hasToken,
  });

  const feedQuery = useQuery({
    queryKey: ["feed"],
    queryFn: () => rawGraphQL<{ feed: FeedConnection }>(FEED_QUERY, { limit: 20 }),
    enabled: hasToken,
  });

  const friendsQuery = useQuery({
    queryKey: ["friends"],
    queryFn: () => rawGraphQL<{ friendsList: FriendConnection[] }>(FRIENDS_LIST_QUERY),
    enabled: hasToken,
  });

  const pendingQuery = useQuery({
    queryKey: ["pendingRequests"],
    queryFn: () =>
      rawGraphQL<{ pendingFriendRequests: FriendConnection[] }>(PENDING_REQUESTS_QUERY),
    enabled: hasToken,
  });

  const authMutation = useMutation({
    mutationFn: async () => {
      if (mode === "login") {
        const res = await rawGraphQL<{ login: AuthPayload }>(LOGIN_MUTATION, {
          input: { email, password },
        });
        return res.login;
      }
      const res = await rawGraphQL<{ register: AuthPayload }>(REGISTER_MUTATION, {
        input: { email, username, password },
      });
      return res.register;
    },
    onSuccess: (payload) => {
      setAccessToken(payload.accessToken);
      setHasToken(true);
      setAuthError(null);
      queryClient.invalidateQueries();
    },
    onError: (err: Error) => {
      setAuthError(err.message || "Authentication failed");
    },
  });

  const createPostMutation = useMutation({
    mutationFn: async () => {
      let mediaKey: string | undefined;
      if (mediaFile) {
        const { uploadPhotoURL } = await rawGraphQL<{
          uploadPhotoURL: PresignedUpload;
        }>(UPLOAD_PHOTO_URL_MUTATION, {
          fileName: mediaFile.name,
          contentType: mediaFile.type || "application/octet-stream",
          category: "post_media",
        });

        await fetch(uploadPhotoURL.uploadUrl, {
          method: "PUT",
          headers: {
            "Content-Type": mediaFile.type || "application/octet-stream",
          },
          body: mediaFile,
        });
        mediaKey = uploadPhotoURL.objectKey;
      }

      return rawGraphQL(CREATE_POST_MUTATION, {
        input: { content: postContent.trim(), mediaKey },
      });
    },
    onSuccess: () => {
      setPostContent("");
      setMediaFile(null);
      setPostError(null);
      queryClient.invalidateQueries({ queryKey: ["feed"] });
    },
    onError: (err: Error) => {
      setPostError(err.message || "Failed to publish post");
    },
  });

  const likeMutation = useMutation({
    mutationFn: (postId: string) =>
      rawGraphQL(LIKE_POST_MUTATION, { postId }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["feed"] });
    },
  });

  const followMutation = useMutation({
    mutationFn: (targetUserId: string) =>
      rawGraphQL(FOLLOW_USER_MUTATION, { targetUserId }),
    onSuccess: () => {
      setFollowIdInput("");
      queryClient.invalidateQueries({ queryKey: ["friends"] });
    },
  });

  const acceptMutation = useMutation({
    mutationFn: (requesterId: string) =>
      rawGraphQL(ACCEPT_FRIEND_REQUEST_MUTATION, { requesterId }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["pendingRequests"] });
      queryClient.invalidateQueries({ queryKey: ["friends"] });
      queryClient.invalidateQueries({ queryKey: ["feed"] });
    },
  });

  const handleAddComment = async (postId: string, content: string) => {
    await rawGraphQL(ADD_COMMENT_MUTATION, {
      input: { postId, content },
    });
    await queryClient.invalidateQueries({ queryKey: ["feed"] });
  };

  if (!hasToken) {
    return (
      <div className="mx-auto mt-10 max-w-md rounded-2xl border border-slate-800 bg-slate-900/80 p-6 shadow-xl">
        <h1 className="text-2xl font-bold text-white">
          {mode === "login" ? "Sign in to Nexus Social" : "Create your account"}
        </h1>
        <p className="mt-1 text-sm text-slate-400">
          Connect with your network via GraphQL, gRPC & Kafka.
        </p>

        <div className="mt-4 flex gap-2 rounded-lg bg-slate-950 p-1 text-xs">
          <button
            type="button"
            onClick={() => setMode("login")}
            className={`flex-1 rounded-md py-2 font-medium transition ${
              mode === "login"
                ? "bg-indigo-600 text-white"
                : "text-slate-400 hover:text-white"
            }`}
          >
            Sign in
          </button>
          <button
            type="button"
            onClick={() => setMode("register")}
            className={`flex-1 rounded-md py-2 font-medium transition ${
              mode === "register"
                ? "bg-indigo-600 text-white"
                : "text-slate-400 hover:text-white"
            }`}
          >
            Register
          </button>
        </div>

        <form
          className="mt-5 space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            authMutation.mutate();
          }}
        >
          <div>
            <label className="block text-xs font-medium text-slate-300">
              Email
            </label>
            <input
              type="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="ada@nexus.dev"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
          </div>

          {mode === "register" && (
            <div>
              <label className="block text-xs font-medium text-slate-300">
                Username
              </label>
              <input
                type="text"
                required
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="ada_lovelace"
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>
          )}

          <div>
            <label className="block text-xs font-medium text-slate-300">
              Password
            </label>
            <input
              type="password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="Password123!"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
            />
          </div>

          {authError && (
            <p className="rounded-lg bg-rose-500/10 px-3 py-2 text-xs text-rose-400">
              {authError}
            </p>
          )}

          <button
            type="submit"
            disabled={authMutation.isPending}
            className="flex w-full items-center justify-center gap-2 rounded-lg bg-indigo-600 px-4 py-2.5 text-sm font-medium text-white transition hover:bg-indigo-500 disabled:opacity-50"
          >
            {authMutation.isPending && (
              <Loader2 className="h-4 w-4 animate-spin" />
            )}
            {mode === "login" ? "Sign in" : "Create account"}
          </button>
        </form>

        <div className="mt-5 rounded-lg border border-slate-800 bg-slate-950/70 p-3 text-xs text-slate-400">
          <p className="font-medium text-slate-300">Seeded demo accounts</p>
          <p className="mt-1">ada@nexus.dev / Password123!</p>
          <p>grace@nexus.dev / Password123!</p>
        </div>
      </div>
    );
  }

  const me = meQuery.data?.me;
  const posts = feedQuery.data?.feed.items ?? [];
  const friends = friendsQuery.data?.friendsList ?? [];
  const pending = pendingQuery.data?.pendingFriendRequests ?? [];

  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <section className="space-y-5 lg:col-span-2">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (!postContent.trim()) return;
            createPostMutation.mutate();
          }}
          className="rounded-xl border border-slate-800 bg-slate-900/70 p-4"
        >
          <textarea
            rows={3}
            value={postContent}
            onChange={(e) => setPostContent(e.target.value)}
            placeholder={
              me
                ? `What's on your mind, @${me.username}?`
                : "Share an update with your network..."
            }
            className="w-full resize-none rounded-lg border border-slate-700 bg-slate-950 p-3 text-sm text-white placeholder-slate-500 focus:border-indigo-500 focus:outline-none"
          />

          <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
            <label className="flex cursor-pointer items-center gap-2 rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300 transition hover:border-slate-500">
              <ImagePlus className="h-4 w-4 text-indigo-400" />
              <span>{mediaFile ? mediaFile.name : "Attach image"}</span>
              <input
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(e) => setMediaFile(e.target.files?.[0] ?? null)}
              />
            </label>

            <button
              type="submit"
              disabled={createPostMutation.isPending || !postContent.trim()}
              className="flex items-center gap-2 rounded-lg bg-indigo-600 px-4 py-1.5 text-sm font-medium text-white transition hover:bg-indigo-500 disabled:opacity-50"
            >
              {createPostMutation.isPending && (
                <Loader2 className="h-4 w-4 animate-spin" />
              )}
              Post
            </button>
          </div>

          {postError && (
            <p className="mt-2 text-xs text-rose-400">{postError}</p>
          )}
        </form>

        {feedQuery.isLoading ? (
          <div className="flex items-center justify-center py-12 text-sm text-slate-400">
            <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            Loading home feed...
          </div>
        ) : feedQuery.isError ? (
          <div className="rounded-xl border border-rose-900/50 bg-rose-950/30 p-4 text-sm text-rose-300">
            Failed to load feed: {(feedQuery.error as Error).message}
          </div>
        ) : posts.length === 0 ? (
          <div className="rounded-xl border border-slate-800 bg-slate-900/40 p-8 text-center text-sm text-slate-400">
            No posts in your timeline yet. Publish a post or connect with friends!
          </div>
        ) : (
          <div className="space-y-4">
            {posts.map((post) => (
              <PostCard
                key={post.id}
                post={post}
                onToggleLike={(id) => likeMutation.mutate(id)}
                onAddComment={handleAddComment}
                isLiking={likeMutation.isPending}
              />
            ))}
          </div>
        )}
      </section>

      <aside className="space-y-5">
        {me && (
          <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4">
            <p className="text-xs uppercase tracking-wider text-slate-400">
              Signed in as
            </p>
            <Link
              href={`/profile/${me.id}`}
              className="mt-1 block text-base font-semibold text-white hover:text-indigo-300"
            >
              @{me.username}
            </Link>
            <p className="mt-0.5 text-xs text-slate-400">{me.email}</p>
            <p className="mt-2 truncate font-mono text-[11px] text-slate-500">
              ID: {me.id}
            </p>
          </div>
        )}

        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4">
          <h2 className="text-sm font-semibold text-white">Connect</h2>
          <form
            className="mt-3 flex gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              if (!followIdInput.trim()) return;
              followMutation.mutate(followIdInput.trim());
            }}
          >
            <input
              type="text"
              value={followIdInput}
              onChange={(e) => setFollowIdInput(e.target.value)}
              placeholder="Target user UUID"
              className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white placeholder-slate-500 focus:border-indigo-500 focus:outline-none"
            />
            <button
              type="submit"
              disabled={followMutation.isPending || !followIdInput.trim()}
              className="flex items-center gap-1 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
            >
              <UserPlus className="h-3.5 w-3.5" />
              Follow
            </button>
          </form>
        </div>

        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4">
          <h2 className="text-sm font-semibold text-white">
            Pending Requests ({pending.length})
          </h2>
          {pending.length === 0 ? (
            <p className="mt-2 text-xs text-slate-500">No pending requests.</p>
          ) : (
            <ul className="mt-3 space-y-2">
              {pending.map((req) => (
                <li
                  key={req.user.userId}
                  className="flex items-center justify-between gap-2 text-xs"
                >
                  <Link
                    href={`/profile/${req.user.userId}`}
                    className="text-slate-200 hover:text-indigo-300"
                  >
                    @{req.user.username}
                  </Link>
                  <button
                    type="button"
                    onClick={() => acceptMutation.mutate(req.user.userId)}
                    className="flex items-center gap-1 rounded bg-emerald-600/80 px-2 py-1 text-[11px] font-medium text-white hover:bg-emerald-500"
                  >
                    <UserCheck className="h-3 w-3" />
                    Accept
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-4">
          <h2 className="text-sm font-semibold text-white">
            Friends ({friends.length})
          </h2>
          {friends.length === 0 ? (
            <p className="mt-2 text-xs text-slate-500">No friends yet.</p>
          ) : (
            <ul className="mt-3 space-y-2">
              {friends.map((f) => (
                <li key={f.user.userId} className="text-xs">
                  <Link
                    href={`/profile/${f.user.userId}`}
                    className="flex items-center justify-between rounded-lg px-2 py-1.5 text-slate-200 transition hover:bg-slate-800"
                  >
                    <span>{f.user.displayName || f.user.username}</span>
                    <span className="text-slate-500">@{f.user.username}</span>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </div>
      </aside>
    </div>
  );
}
