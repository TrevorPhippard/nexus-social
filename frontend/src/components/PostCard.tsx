"use client";

import Link from "next/link";
import { useState } from "react";
import { Heart, MessageSquare, Send } from "lucide-react";
import type { Post } from "@/lib/operations";

interface PostCardProps {
  post: Post;
  onToggleLike: (postId: string) => void;
  onAddComment: (postId: string, content: string) => Promise<void>;
  isLiking?: boolean;
}

export function PostCard({
  post,
  onToggleLike,
  onAddComment,
  isLiking = false,
}: PostCardProps) {
  const [showComments, setShowComments] = useState(false);
  const [commentText, setCommentText] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const authorName = post.author?.displayName || post.author?.username || "User";
  const authorHandle = post.author?.username || post.authorId;

  const handleSubmitComment = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = commentText.trim();
    if (!trimmed) return;
    setSubmitting(true);
    try {
      await onAddComment(post.id, trimmed);
      setCommentText("");
      setShowComments(true);
    } finally {
      setSubmitting(false);
    }
  };

  const mediaSrc =
    post.mediaUrl &&
    (post.mediaUrl.startsWith("http://") || post.mediaUrl.startsWith("https://"))
      ? post.mediaUrl
      : null;

  return (
    <article className="rounded-xl border border-slate-800 bg-slate-900/70 p-5 shadow-sm">
      <div className="flex items-center justify-between gap-3">
        <Link
          href={`/profile/${post.authorId}`}
          className="flex items-center gap-3 group"
        >
          <div className="flex h-10 w-10 items-center justify-center rounded-full bg-indigo-500/20 text-sm font-semibold text-indigo-300">
            {authorName.slice(0, 2).toUpperCase()}
          </div>
          <div>
            <p className="font-medium text-white group-hover:text-indigo-300 transition">
              {authorName}
            </p>
            <p className="text-xs text-slate-400">@{authorHandle}</p>
          </div>
        </Link>
        <time className="text-xs text-slate-500">
          {post.createdAt ? new Date(post.createdAt).toLocaleString() : ""}
        </time>
      </div>

      <p className="mt-3 whitespace-pre-wrap text-sm leading-relaxed text-slate-200">
        {post.content}
      </p>

      {mediaSrc && (
        <div className="mt-3 overflow-hidden rounded-lg border border-slate-800">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img
            src={mediaSrc}
            alt="Post attachment"
            className="max-h-96 w-full object-cover"
          />
        </div>
      )}

      {!mediaSrc && post.mediaUrl && (
        <p className="mt-2 text-xs text-slate-500">Attachment: {post.mediaUrl}</p>
      )}

      <div className="mt-4 flex items-center gap-4 border-t border-slate-800/80 pt-3 text-sm">
        <button
          type="button"
          disabled={isLiking}
          onClick={() => onToggleLike(post.id)}
          className={`flex items-center gap-1.5 rounded-lg px-2.5 py-1 transition ${
            post.likedByMe
              ? "bg-rose-500/15 text-rose-400"
              : "text-slate-400 hover:bg-slate-800 hover:text-slate-200"
          }`}
        >
          <Heart
            className={`h-4 w-4 ${post.likedByMe ? "fill-current" : ""}`}
          />
          <span>{post.likeCount}</span>
        </button>

        <button
          type="button"
          onClick={() => setShowComments((v) => !v)}
          className="flex items-center gap-1.5 rounded-lg px-2.5 py-1 text-slate-400 transition hover:bg-slate-800 hover:text-slate-200"
        >
          <MessageSquare className="h-4 w-4" />
          <span>{post.commentCount}</span>
        </button>
      </div>

      {showComments && (
        <div className="mt-4 space-y-3 border-t border-slate-800/80 pt-3">
          {post.comments && post.comments.length > 0 ? (
            <ul className="space-y-2">
              {post.comments.map((c) => (
                <li
                  key={c.id}
                  className="rounded-lg bg-slate-950/70 px-3 py-2 text-xs"
                >
                  <div className="flex items-center justify-between text-slate-400">
                    <Link
                      href={`/profile/${c.authorId}`}
                      className="font-medium text-indigo-300 hover:underline"
                    >
                      @{c.author?.username || c.authorId}
                    </Link>
                    <span>
                      {c.createdAt
                        ? new Date(c.createdAt).toLocaleTimeString()
                        : ""}
                    </span>
                  </div>
                  <p className="mt-1 text-slate-200">{c.content}</p>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-xs text-slate-500">No comments yet.</p>
          )}

          <form onSubmit={handleSubmitComment} className="flex gap-2">
            <input
              type="text"
              value={commentText}
              onChange={(e) => setCommentText(e.target.value)}
              placeholder="Write a comment..."
              className="flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-1.5 text-xs text-white placeholder-slate-500 focus:border-indigo-500 focus:outline-none"
            />
            <button
              type="submit"
              disabled={submitting || !commentText.trim()}
              className="flex items-center gap-1 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-indigo-500 disabled:opacity-50"
            >
              <Send className="h-3.5 w-3.5" />
              Reply
            </button>
          </form>
        </div>
      )}
    </article>
  );
}
