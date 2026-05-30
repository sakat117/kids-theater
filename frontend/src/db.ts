import Dexie, { type Table } from 'dexie';

export interface Video {
  id: string; // YouTube ID (11 chars)
  title: string;
  tags: string[];
  createdAt: number;
  airtableRecordId?: string; // Airtable Record ID
}

export interface TagCategory {
  tag: string;       // プライマリキー
  category: string;  // 大分類名
}

class VideoDatabase extends Dexie {
  videos!: Table<Video>;
  tagCategories!: Table<TagCategory>;

  constructor() {
    super('VideoDatabase');
    this.version(2).stores({
      videos: 'id, title, *tags, createdAt',
      tagCategories: 'tag, category'
    });
  }
}

export const db = new VideoDatabase();
