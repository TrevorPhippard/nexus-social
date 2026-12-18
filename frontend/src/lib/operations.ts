export interface User {
  id: string;
  email: string;
  username: string;
  roles: string[];
}

export interface Profile {
  userId: string;
  username: string;
  displayName: string;
  bio: string;
  avatarUrl: string;
  photos: string[];
  isFriend: boolean;
  relationshipStatus: string;
  updatedAt: string;
}

export interface Comment {
  id: string;
  postId: string;
  authorId: string;
  author: Pick<Profile, "userId" | "username" | "displayName" | "avatarUrl">;
  parentId?: string | null;
  content: string;
  createdAt: string;
}

export interface Post {
  id: string;
  authorId: string;
  author: Pick<Profile, "userId" | "username" | "displayName" | "avatarUrl">;
  content: string;
  mediaUrl?: string | null;
  likeCount: number;
  commentCount: number;
  likedByMe: boolean;
  comments: Comment[];
  createdAt: string;
}

export interface FeedConnection {
  items: Post[];
  nextCursor?: string | null;
  hasMore: boolean;
}

export interface FriendConnection {
  user: Pick<Profile, "userId" | "username" | "displayName" | "avatarUrl">;
  status: string;
  establishedAt: string;
}

export interface AuthPayload {
  accessToken: string;
  refreshToken: string;
  expiresIn: number;
  user: User;
}

export interface PresignedUpload {
  uploadUrl: string;
  objectKey: string;
  publicReadUrl: string;
  expiresInSeconds: number;
}

export const ME_QUERY = /* GraphQL */ `
  query Me {
    me {
      id
      email
      username
      roles
    }
  }
`;

export const PROFILE_QUERY = /* GraphQL */ `
  query Profile($userId: ID!) {
    profile(userId: $userId) {
      userId
      username
      displayName
      bio
      avatarUrl
      photos
      isFriend
      relationshipStatus
      updatedAt
    }
  }
`;

export const FEED_QUERY = /* GraphQL */ `
  query Feed($limit: Int = 10, $cursor: String) {
    feed(limit: $limit, cursor: $cursor) {
      items {
        id
        authorId
        author {
          userId
          username
          displayName
          avatarUrl
        }
        content
        mediaUrl
        likeCount
        commentCount
        likedByMe
        comments {
          id
          postId
          authorId
          author {
            userId
            username
            displayName
            avatarUrl
          }
          parentId
          content
          createdAt
        }
        createdAt
      }
      nextCursor
      hasMore
    }
  }
`;

export const FRIENDS_LIST_QUERY = /* GraphQL */ `
  query FriendsList($userId: ID) {
    friendsList(userId: $userId) {
      user {
        userId
        username
        displayName
        avatarUrl
      }
      status
      establishedAt
    }
  }
`;

export const PENDING_REQUESTS_QUERY = /* GraphQL */ `
  query PendingFriendRequests {
    pendingFriendRequests {
      user {
        userId
        username
        displayName
        avatarUrl
      }
      status
      establishedAt
    }
  }
`;

export const REGISTER_MUTATION = /* GraphQL */ `
  mutation Register($input: RegisterInput!) {
    register(input: $input) {
      accessToken
      refreshToken
      expiresIn
      user {
        id
        email
        username
        roles
      }
    }
  }
`;

export const LOGIN_MUTATION = /* GraphQL */ `
  mutation Login($input: LoginInput!) {
    login(input: $input) {
      accessToken
      refreshToken
      expiresIn
      user {
        id
        email
        username
        roles
      }
    }
  }
`;

export const UPDATE_PROFILE_MUTATION = /* GraphQL */ `
  mutation UpdateProfile($input: UpdateProfileInput!) {
    updateProfile(input: $input) {
      userId
      username
      displayName
      bio
      avatarUrl
      photos
      isFriend
      relationshipStatus
      updatedAt
    }
  }
`;

export const UPLOAD_PHOTO_URL_MUTATION = /* GraphQL */ `
  mutation UploadPhotoURL($fileName: String!, $contentType: String!, $category: String = "post_media") {
    uploadPhotoURL(fileName: $fileName, contentType: $contentType, category: $category) {
      uploadUrl
      objectKey
      publicReadUrl
      expiresInSeconds
    }
  }
`;

export const CREATE_POST_MUTATION = /* GraphQL */ `
  mutation CreatePost($input: CreatePostInput!) {
    createPost(input: $input) {
      id
      authorId
      content
      mediaUrl
      likeCount
      commentCount
      likedByMe
      createdAt
    }
  }
`;

export const LIKE_POST_MUTATION = /* GraphQL */ `
  mutation LikePost($postId: ID!) {
    likePost(postId: $postId) {
      postId
      likeCount
      liked
    }
  }
`;

export const ADD_COMMENT_MUTATION = /* GraphQL */ `
  mutation AddComment($input: AddCommentInput!) {
    addComment(input: $input) {
      id
      postId
      authorId
      parentId
      content
      createdAt
    }
  }
`;

export const FOLLOW_USER_MUTATION = /* GraphQL */ `
  mutation FollowUser($targetUserId: ID!) {
    followUser(targetUserId: $targetUserId) {
      success
      status
    }
  }
`;

export const UNFOLLOW_USER_MUTATION = /* GraphQL */ `
  mutation UnfollowUser($targetUserId: ID!) {
    unfollowUser(targetUserId: $targetUserId) {
      success
      status
    }
  }
`;

export const ACCEPT_FRIEND_REQUEST_MUTATION = /* GraphQL */ `
  mutation AcceptFriendRequest($requesterId: ID!) {
    acceptFriendRequest(requesterId: $requesterId) {
      success
      status
    }
  }
`;
