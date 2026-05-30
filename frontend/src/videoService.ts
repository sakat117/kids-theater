import { db, type Video } from './db';
import {
  isAirtableEnabled,
  createAirtableRecord,
  updateAirtableRecord,
  deleteAirtableRecord,
  findAirtableRecordIdByVideoId
} from './airtable';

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
            createdAt: Date.now()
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
      await db.videos.put(v);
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
 * Extract YouTube 11-character video ID from a URL or return the original ID.
 */
export function extractVideoId(url: string): string {
  const regExp = /^.*(youtu.be\/|v\/|u\/\w\/|embed\/|watch\?v=|\&v=)([^#\&\?]*).*/;
  const match = url.match(regExp);
  return (match && match[2].length === 11) ? match[2] : url;
}

/**
 * Add a new video to local IndexedDB and sync with Airtable if enabled.
 */
export async function addVideo(videoId: string, titleVal: string, tags: string[]): Promise<Video> {
  const videoData: Video = {
    id: videoId,
    title: titleVal,
    tags: tags,
    createdAt: Date.now()
  };

  if (isAirtableEnabled()) {
    try {
      const airtableRecordId = await createAirtableRecord(videoData);
      videoData.airtableRecordId = airtableRecordId;
    } catch (ae) {
      console.error('Failed to upload newly added video to Airtable:', ae);
    }
  }

  await db.videos.put(videoData);
  return videoData;
}

/**
 * Delete a video from IndexedDB and sync delete with Airtable if enabled.
 */
export async function deleteVideo(id: string): Promise<void> {
  const video = await db.videos.get(id);
  if (video && isAirtableEnabled()) {
    let airtableRecordId = video.airtableRecordId;
    if (!airtableRecordId) {
      airtableRecordId = await findAirtableRecordIdByVideoId(id) || undefined;
    }
    if (airtableRecordId) {
      try {
        await deleteAirtableRecord(airtableRecordId);
      } catch (ae) {
        console.error('Failed to delete video from Airtable:', ae);
      }
    }
  }

  await db.videos.delete(id);
}

/**
 * Update video title and tags in IndexedDB and Airtable if enabled.
 */
export async function updateVideo(id: string, newTitle: string, newTags: string[]): Promise<void> {
  const video = await db.videos.get(id);
  let updatedAirtableRecordId: string | undefined = video?.airtableRecordId;

  if (video && isAirtableEnabled()) {
    if (!updatedAirtableRecordId) {
      updatedAirtableRecordId = await findAirtableRecordIdByVideoId(id) || undefined;
    }
    if (updatedAirtableRecordId) {
      try {
        await updateAirtableRecord(updatedAirtableRecordId, { title: newTitle, tags: newTags });
      } catch (ae) {
        console.error('Failed to update video in Airtable:', ae);
      }
    } else {
      try {
        updatedAirtableRecordId = await createAirtableRecord({
          id,
          title: newTitle,
          tags: newTags,
          createdAt: video.createdAt
        });
      } catch (ae) {
        console.error('Failed to create edited video on Airtable:', ae);
      }
    }
  }

  await db.videos.update(id, {
    title: newTitle,
    tags: newTags,
    ...(updatedAirtableRecordId ? { airtableRecordId: updatedAirtableRecordId } : {})
  });
}
