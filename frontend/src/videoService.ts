import { db, type Video } from './db';
import {
  isAirtableEnabled,
  createAirtableRecord,
  updateAirtableRecord,
  deleteAirtableRecord,
  findAirtableRecordIdByVideoId
} from './airtable';
import {
  isBQEnabled,
  createVideo as bqCreateVideo,
  updateVideo as bqUpdateVideo,
  deleteVideo as bqDeleteVideo,
} from './bigquery';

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
 * Add a new video to local IndexedDB and sync with remote if enabled.
 */
export async function addVideo(videoId: string, titleVal: string, tags: string[]): Promise<Video> {
  const videoData: Video = {
    id: videoId,
    title: titleVal,
    tags: tags,
    createdAt: Date.now()
  };

  if (isBQEnabled()) {
    try {
      await bqCreateVideo(videoData);
    } catch (e) {
      console.error('Failed to upload video to BigQuery:', e);
    }
  } else if (isAirtableEnabled()) {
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
 * Delete a video from IndexedDB and sync delete with remote if enabled.
 */
export async function deleteVideo(id: string): Promise<void> {
  const video = await db.videos.get(id);

  if (isBQEnabled()) {
    try {
      await bqDeleteVideo(id);
    } catch (e) {
      console.error('Failed to delete video from BigQuery:', e);
    }
  } else if (video && isAirtableEnabled()) {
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
 * Update video title and tags in IndexedDB and remote if enabled.
 */
export async function updateVideo(id: string, newTitle: string, newTags: string[]): Promise<void> {
  if (isBQEnabled()) {
    try {
      await bqUpdateVideo(id, newTitle, newTags);
    } catch (e) {
      console.error('Failed to update video in BigQuery:', e);
    }
  } else {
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
            createdAt: Date.now()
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
    return;
  }

  await db.videos.update(id, {
    title: newTitle,
    tags: newTags
  });
}
