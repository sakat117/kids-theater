import { db, type Video } from './db';
import {
  isSyncEnabled,
  createVideo as apiCreateVideo,
  updateVideo as apiUpdateVideo,
  deleteVideo as apiDeleteVideo,
} from './api';

export const DEFAULT_VIDEOS: Video[] = [
  { id: 'jNQXAC9IVRw', title: 'Me at the zoo', tags: ['サンプル'], createdAt: Date.now() }
];

/**
 * Migrate legacy localStorage data to IndexedDB and seed default videos if empty.
 */
export async function migrateAndSeedDb(): Promise<void> {
  const saved = localStorage.getItem('yt_safe_videos');
  if (saved) {
    try {
      const oldVideos = JSON.parse(saved) as { id: string; title: string }[];
      for (const ov of oldVideos) {
        // Only put if it doesn't already exist to avoid overwriting modified data
        const exists = await db.videos.get(ov.id);
        if (!exists) {
          await db.videos.put({
            id: ov.id,
            title: ov.title,
            tags: ['移行データ'],
            createdAt: Date.now(),
            localOrigin: true
          });
        }
      }
      localStorage.removeItem('yt_safe_videos');
    } catch (e) {
      console.error('Migration failed:', e);
    }
  }

  // Set default videos if DB is empty
  const count = await db.videos.count();
  if (count === 0) {
    for (const v of DEFAULT_VIDEOS) {
      await db.videos.put({ ...v, localOrigin: true });
    }
  }
}

/**
 * Fetch all video records ordered by creation date descending.
 */
export async function getVideos(): Promise<Video[]> {
  return db.videos.orderBy('createdAt').reverse().toArray();
}

/**
 * Fetch all tag category mappings.
 */
export async function getTagCategories() {
  return db.tagCategories.toArray();
}

/**
 * Add a new video to local IndexedDB and sync with remote if enabled.
 */
export async function addVideo(videoId: string, titleVal: string, tags: string[]): Promise<Video> {
  const videoData: Video = {
    id: videoId,
    title: titleVal,
    tags: tags,
    createdAt: Date.now()
  };

  if (isSyncEnabled()) {
    await apiCreateVideo(videoData);
  } else {
    // Added while offline: mark as local-origin so the next sync pushes it.
    videoData.localOrigin = true;
  }

  await db.deletions.delete(videoId);
  await db.videos.put(videoData);
  return videoData;
}

/**
 * Delete a video from IndexedDB and sync delete with remote if enabled.
 */
export async function deleteVideo(id: string): Promise<void> {
  if (isSyncEnabled()) {
    await apiDeleteVideo(id);
  } else {
    // Record a tombstone so the next sync propagates the delete to the
    // server instead of pulling the stale copy back into the local DB.
    await db.deletions.put({ videoId: id, deletedAt: Date.now() });
  }

  await db.videos.delete(id);
}

/**
 * Update video title and tags in IndexedDB and remote if enabled.
 */
export async function updateVideo(id: string, newTitle: string, newTags: string[]): Promise<void> {
  if (isSyncEnabled()) {
    await apiUpdateVideo(id, newTitle, newTags);
  }

  await db.videos.update(id, {
    title: newTitle,
    tags: newTags
  });
}
