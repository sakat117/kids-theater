import { type Video, type TagCategory } from './db';

// Base URL for the local backend API server
const API_BASE = window.location.origin;

// ---- Config ----
export interface SyncConfig {
  enabled: boolean;
}

export function getSyncConfig(): SyncConfig {
  const stored = localStorage.getItem('yt_sync_enabled') ?? localStorage.getItem('yt_bq_enabled');
  return { enabled: stored !== 'false' };
}

export function isSyncEnabled(): boolean {
  return getSyncConfig().enabled;
}

// ---- Videos ----

export async function fetchVideos(): Promise<Video[]> {
  const res = await fetch(`${API_BASE}/api/videos`);
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to fetch videos: ${res.status} - ${text}`);
  }
  return res.json();
}

export async function createVideo(video: Video): Promise<Video> {
  const res = await fetch(`${API_BASE}/api/videos`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(video),
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to create video: ${res.status} - ${text}`);
  }
  return res.json();
}

export async function updateVideo(videoId: string, title: string, tags: string[]): Promise<void> {
  const res = await fetch(`${API_BASE}/api/videos/${encodeURIComponent(videoId)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ title, tags }),
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to update video: ${res.status} - ${text}`);
  }
}

export async function deleteVideo(videoId: string): Promise<void> {
  const res = await fetch(`${API_BASE}/api/videos/${encodeURIComponent(videoId)}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to delete video: ${res.status} - ${text}`);
  }
}

// ---- Tag Categories ----

export async function fetchTagCategories(): Promise<TagCategory[]> {
  const res = await fetch(`${API_BASE}/api/tag-categories`);
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to fetch tag categories: ${res.status} - ${text}`);
  }
  return res.json();
}

export async function createTagCategory(tc: TagCategory): Promise<TagCategory> {
  const res = await fetch(`${API_BASE}/api/tag-categories`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(tc),
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to create tag category: ${res.status} - ${text}`);
  }
  return res.json();
}

export async function updateTagCategory(tag: string, category: string): Promise<void> {
  const res = await fetch(`${API_BASE}/api/tag-categories/${encodeURIComponent(tag)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ category }),
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to update tag category: ${res.status} - ${text}`);
  }
}

export async function deleteTagCategory(tag: string): Promise<void> {
  const res = await fetch(`${API_BASE}/api/tag-categories/${encodeURIComponent(tag)}`, {
    method: 'DELETE',
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to delete tag category: ${res.status} - ${text}`);
  }
}

// ---- Sync ----

export interface SyncResult {
  added: number;
  updated: number;
  deleted: number;
  pushed: number;
}

/**
 * Synchronize local IndexedDB with the backend API.
 */
export async function syncWithServer(): Promise<SyncResult> {
  // 1. Fetch all data from BigQuery
  const apiVideos = await fetchVideos();
  const apiTagCategories = await fetchTagCategories();

  // 2. Fetch local IndexedDB data
  const { db } = await import('./db');
  const localVideos = await db.videos.toArray();
  const localTagCategories = await db.tagCategories.toArray();

  // 3. Build API maps
  const apiVideoMap = new Map<string, Video>();
  for (const v of apiVideos) {
    apiVideoMap.set(v.id, v);
  }
  const apiTagCatMap = new Map<string, TagCategory>();
  for (const tc of apiTagCategories) {
    apiTagCatMap.set(tc.tag, tc);
  }

  // 4. Sync API -> Local
  let added = 0;
  let updated = 0;
  let deleted = 0;
  let pushed = 0;

  // 4a. Add/update local videos from the API
  for (const [id, av] of apiVideoMap.entries()) {
    const local = await db.videos.get(id);
    if (!local) {
      await db.videos.put({ ...av });
      added++;
    } else if (local.title !== av.title || JSON.stringify(local.tags) !== JSON.stringify(av.tags)) {
      await db.videos.put({ ...av });
      updated++;
    }
  }

  // 4b. Push local-only videos to the API (do this before deletion so we do not delete what we just pushed)
  for (const local of localVideos) {
    if (!apiVideoMap.has(local.id)) {
      await createVideo(local);
      pushed++;
      apiVideoMap.set(local.id, local);
    }
  }

  // 4c. Remove local videos that were deleted from the API (only those not pushed above)
  for (const local of localVideos) {
    if (!apiVideoMap.has(local.id)) {
      await db.videos.delete(local.id);
      deleted++;
    }
  }

  // 5. Sync Tag Categories
  // 5a. Clear local and reload from the API
  await db.tagCategories.clear();
  if (apiTagCategories.length > 0) {
    await db.tagCategories.bulkPut(apiTagCategories);
  }

  // 5b. Push local tag categories not in the API and add them back to local
  for (const local of localTagCategories) {
    if (!apiTagCatMap.has(local.tag)) {
      try {
        await createTagCategory(local);
        await db.tagCategories.put(local);
        pushed++;
      } catch (e) {
        console.warn('Failed to push tag category to the API:', local.tag, e);
      }
    }
  }

  return { added, updated, deleted, pushed };
}
