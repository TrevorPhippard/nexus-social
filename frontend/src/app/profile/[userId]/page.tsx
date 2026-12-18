"use client";

import { useState } from "react";
import { useParams } from "next/navigation";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, UserMinus, UserPlus, Save } from "lucide-react";
import { rawGraphQL } from "@/lib/graphql-client";
import {
  FOLLOW_USER_MUTATION,
  ME_QUERY,
  PROFILE_QUERY,
  UNFOLLOW_USER_MUTATION,
  UPDATE_PROFILE_MUTATION,
  type Profile,
  type User,
} from "@/lib/operations";

export default function ProfilePage() {
  const params = useParams<{ userId: string }>();
  const userId = params.userId;
  const queryClient = useQueryClient();

  const meQuery = useQuery({
    queryKey: ["me"],
    queryFn: () => rawGraphQL<{ me: User | null }>(ME_QUERY),
  });

  const profileQuery = useQuery({
    queryKey: ["profile", userId],
    queryFn: () =>
      rawGraphQL<{ profile: Profile }>(PROFILE_QUERY, { userId }),
    enabled: Boolean(userId),
  });

  const profile = profileQuery.data?.profile;
  const isMe = meQuery.data?.me?.id === userId;

  const [displayName, setDisplayName] = useState("");
  const [bio, setBio] = useState("");
  const [editing, setEditing] = useState(false);

  const updateMutation = useMutation({
    mutationFn: () =>
      rawGraphQL(UPDATE_PROFILE_MUTATION, {
        input: {
          displayName: displayName || undefined,
          bio: bio || undefined,
        },
      }),
    onSuccess: () => {
      setEditing(false);
      queryClient.invalidateQueries({ queryKey: ["profile", userId] });
    },
  });

  const followMutation = useMutation({
    mutationFn: () =>
      profile?.isFriend || profile?.relationshipStatus === "PENDING"
        ? rawGraphQL(UNFOLLOW_USER_MUTATION, { targetUserId: userId })
        : rawGraphQL(FOLLOW_USER_MUTATION, { targetUserId: userId }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["profile", userId] });
      queryClient.invalidateQueries({ queryKey: ["friends"] });
    },
  });

  if (profileQuery.isLoading) {
    return (
      <div className="flex items-center justify-center py-16 text-sm text-slate-400">
        <Loader2 className="mr-2 h-4 w-4 animate-spin" />
        Loading profile...
      </div>
    );
  }

  if (profileQuery.isError || !profile) {
    return (
      <div className="rounded-xl border border-rose-900/50 bg-rose-950/30 p-6 text-sm text-rose-300">
        Could not load profile.
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="rounded-2xl border border-slate-800 bg-slate-900/70 p-6">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex items-center gap-4">
            <div className="flex h-16 w-16 items-center justify-center rounded-full bg-indigo-500/20 text-xl font-bold text-indigo-300">
              {(profile.displayName || profile.username).slice(0, 2).toUpperCase()}
            </div>
            <div>
              <h1 className="text-2xl font-bold text-white">
                {profile.displayName || profile.username}
              </h1>
              <p className="text-sm text-slate-400">@{profile.username}</p>
              <p className="mt-2 text-sm text-slate-200">
                {profile.bio || "No bio added yet."}
              </p>
            </div>
          </div>

          {isMe ? (
            <button
              type="button"
              onClick={() => {
                setDisplayName(profile.displayName);
                setBio(profile.bio);
                setEditing((v) => !v);
              }}
              className="rounded-lg border border-slate-700 px-3 py-1.5 text-xs font-medium text-slate-200 hover:border-slate-500"
            >
              {editing ? "Cancel" : "Edit profile"}
            </button>
          ) : (
            <button
              type="button"
              disabled={followMutation.isPending}
              onClick={() => followMutation.mutate()}
              className="flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
            >
              {profile.isFriend || profile.relationshipStatus === "PENDING" ? (
                <>
                  <UserMinus className="h-4 w-4" />
                  {profile.isFriend ? "Unfriend" : "Cancel request"}
                </>
              ) : (
                <>
                  <UserPlus className="h-4 w-4" />
                  Follow
                </>
              )}
            </button>
          )}
        </div>

        {editing && (
          <form
            className="mt-6 space-y-3 border-t border-slate-800 pt-4"
            onSubmit={(e) => {
              e.preventDefault();
              updateMutation.mutate();
            }}
          >
            <div>
              <label className="block text-xs text-slate-400">Display Name</label>
              <input
                type="text"
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>
            <div>
              <label className="block text-xs text-slate-400">Bio</label>
              <textarea
                rows={2}
                value={bio}
                onChange={(e) => setBio(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white focus:border-indigo-500 focus:outline-none"
              />
            </div>
            <button
              type="submit"
              disabled={updateMutation.isPending}
              className="flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-500"
            >
              <Save className="h-3.5 w-3.5" />
              Save changes
            </button>
          </form>
        )}
      </div>

      <div className="rounded-2xl border border-slate-800 bg-slate-900/70 p-6">
        <h2 className="text-sm font-semibold text-white">
          Photos ({profile.photos.length})
        </h2>
        {profile.photos.length === 0 ? (
          <p className="mt-2 text-xs text-slate-500">No photos uploaded yet.</p>
        ) : (
          <div className="mt-4 grid gap-3 sm:grid-cols-2 md:grid-cols-3">
            {profile.photos.map((url) => (
              <div
                key={url}
                className="overflow-hidden rounded-lg border border-slate-800 bg-slate-950"
              >
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img
                  src={url}
                  alt="User upload"
                  className="h-44 w-full object-cover"
                />
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
