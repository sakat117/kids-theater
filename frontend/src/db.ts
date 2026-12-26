import Dexie, { type Table } from 'dexie';

export interface Video {
  id: string; // YouTube ID (11 chars)
  title: string;
  tags: string[];
  createdAt: number;
  // true when the record was created on this device (offline add, legacy
  // migration, default seed) and not yet confirmed on the server. Only these
  // are pushed by sync; server-origin records are never pushed back, so a
  // delete in the web admin is never undone by a local sync.
  localOrigin?: boolean;
}

export interface TagCategory {
  tag: string;       // プライマリキー
  category: string;  // 大分類名
}

// Tombstone for a video deleted while sync was disabled, so the next sync
// propagates the delete instead of pulling the stale server copy back.
export interface Deletion {
  videoId: string; // プライマリキー
  deletedAt: number;
}

class VideoDatabase extends Dexie {
  videos!: Table<Video>;
  tagCategories!: Table<TagCategory>;
  deletions!: Table<Deletion>;

  constructor() {
    super('VideoDatabase');
    this.version(2).stores({
      videos: 'id, title, *tags, createdAt',
      tagCategories: 'tag, category'
    });
    this.version(3).stores({
      videos: 'id, title, *tags, createdAt',
      tagCategories: 'tag, category',
      deletions: 'videoId'
    });
  }
}

export const db = new VideoDatabase();
