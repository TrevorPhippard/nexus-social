import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { PostCard } from "../PostCard";
import type { Post } from "@/lib/operations";

const samplePost: Post = {
  id: "post-1",
  authorId: "user-1",
  author: {
    userId: "user-1",
    username: "ada_lovelace",
    displayName: "Ada Lovelace",
    avatarUrl: "",
  },
  content: "Transactional outbox keeps Postgres and Kafka in sync.",
  mediaUrl: null,
  likeCount: 3,
  commentCount: 1,
  likedByMe: false,
  comments: [
    {
      id: "c-1",
      postId: "post-1",
      authorId: "user-2",
      author: {
        userId: "user-2",
        username: "grace_hopper",
        displayName: "Grace Hopper",
        avatarUrl: "",
      },
      content: "Clean architecture!",
      createdAt: "2026-12-14T12:00:00Z",
    },
  ],
  createdAt: "2026-12-14T11:00:00Z",
};

describe("PostCard", () => {
  it("renders author, content, and triggers like and comment handlers", async () => {
    const onToggleLike = vi.fn();
    const onAddComment = vi.fn().mockResolvedValue(undefined);

    render(
      <PostCard
        post={samplePost}
        onToggleLike={onToggleLike}
        onAddComment={onAddComment}
      />
    );

    expect(screen.getByText("Ada Lovelace")).toBeInTheDocument();
    expect(screen.getByText("@ada_lovelace")).toBeInTheDocument();
    expect(
      screen.getByText("Transactional outbox keeps Postgres and Kafka in sync.")
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "3" }));
    expect(onToggleLike).toHaveBeenCalledWith("post-1");

    fireEvent.click(screen.getByRole("button", { name: "1" }));
    expect(screen.getByText("Clean architecture!")).toBeInTheDocument();

    const input = screen.getByPlaceholderText("Write a comment...");
    fireEvent.change(input, { target: { value: "Agreed!" } });
    fireEvent.click(screen.getByRole("button", { name: "Reply" }));

    await waitFor(() => {
      expect(onAddComment).toHaveBeenCalledWith("post-1", "Agreed!");
    });
  });
});
