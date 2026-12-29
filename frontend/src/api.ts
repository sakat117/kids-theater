import { db, type Video, type TagCategory } from './db';

// Base URL for the local backend API server
const API_BASE = window.location.origin;

// ---- Config ----
export interface SyncConfig {
  enabled: boolean;
}

let backendSyncAvailable = false;

export async function probeBackendStatus(): Promise<boolean> {
  try {
    const res = await fetch(`${API_BASE}/api/status`);
    if (!res.ok) {
      backendSyncAvailable = false;
      return false;
    }
    const data = await res.json();
    backendSyncAvailable = Boolean(data && data.syncAvailable);
    return backendSyncAvailable;
  } catch {
    backendSyncAvailable = false;
    return false;
  }
}

export function getSyncConfig(): SyncConfig {
  const stored = localStorage.getItem('yt_sync_enabled') ?? localStorage.getItem('yt_bq_enabled');
  return { enabled: stored !== 'false' };
}

export function isSyncEnabled(): boolean {
  return backendSyncAvailable && getSyncConfig().enabled;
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
 *
 * The server is the source of truth for existence: videos deleted remotely
 * (e.g. in the web admin) are removed locally as well and are never pushed
 * back. Only records created on this device (localOrigin) are pushed, and
 * deletes made while sync was disabled are propagated via tombstones.
 */
export async function syncWithServer(): Promise<SyncResult> {
  // 1. Fetch all data from the backend API
  const apiVideos = await fetchVideos();
  const apiTagCategories = await fetchTagCategories();

  // 2. Fetch local IndexedDB data
  const localVideos = await db.videos.toArray();

  // 3. Build API maps
  const apiVideoMap = new Map<string, Video>();
  for (const v of apiVideos) {
    apiVideoMap.set(v.id, v);
  }

  // 4. Propagate deletes recorded while sync was disabled (tombstones):
  //    remove the stale server copy instead of pulling it back into the local DB.
  const tombstones = await db.deletions.toArray();
  const suppressedDeletes = new Set<string>();
  for (const tomb of tombstones) {
    const av = apiVideoMap.get(tomb.videoId);
    if (!av) {
      await db.deletions.delete(tomb.videoId);
      continue;
    }
    if (av.createdAt > tomb.deletedAt) {
      // The server holds a copy added after the local delete: keep it and drop the tombstone.
      await db.deletions.delete(tomb.videoId);
      continue;
    }
    try {
      await deleteVideo(tomb.videoId);
      apiVideoMap.delete(tomb.videoId);
      await db.deletions.delete(tomb.videoId);
    } catch (e) {
      console.warn('Failed to propagate delete to the API:', tomb.videoId, e);
      suppressedDeletes.add(tomb.videoId);
    }
  }

  // 5. Sync API -> Local
  let added = 0;
  let updated = 0;
  let deleted = 0;
  let pushed = 0;

  // 5a. Add/update local videos from the API
  for (const [id, av] of apiVideoMap.entries()) {
    if (suppressedDeletes.has(id)) continue;
    const local = await db.videos.get(id);
    if (!local) {
      await db.videos.put({ ...av });
      added++;
    } else if (local.title !== av.title || JSON.stringify(local.tags) !== JSON.stringify(av.tags)) {
      await db.videos.put({ ...av });
      updated++;
    } else if (local.localOrigin) {
      // Confirmed on the server now: stop treating it as a local-only record.
      await db.videos.update(id, { localOrigin: false });
    }
  }

  // 5b. Push local-origin videos missing from the server (offline adds, legacy
  // migration, default seeds). Do this before deletion so we do not delete what we just pushed.
  for (const local of localVideos) {
    if (!apiVideoMap.has(local.id) && local.localOrigin) {
      try {
        await createVideo(local);
        pushed++;
        apiVideoMap.set(local.id, local);
        await db.videos.update(local.id, { localOrigin: false });
      } catch (e) {
        console.warn('Failed to push video to the API:', local.id, e);
      }
    }
  }

  // 5c. Remove local videos that were deleted from the server and are not
  // local-origin (server-side deletes win; pushed ones were added back above)
  for (const local of localVideos) {
    if (!apiVideoMap.has(local.id) && !local.localOrigin) {
      await db.videos.delete(local.id);
      deleted++;
    }
  }

  // 6. Sync Tag Categories: server is the source of truth (managed in the web admin)
  await db.tagCategories.clear();
  if (apiTagCategories.length > 0) {
    await db.tagCategories.bulkPut(apiTagCategories);
  }

  return { added, updated, deleted, pushed };
}

// ---- Watch Telemetry (Local OpenObserve via Go backend) ----

export interface WatchTagDetail {
  tag: string;
  category: string;
}

export interface WatchEventPayload {
  action: 'play_start' | 'play_end';
  watchId?: string;
  videoId: string;
  title: string;
  tags: string[];
  categories: string[];
  tagDetails?: WatchTagDetail[];
  playbackMode: 'single' | 'continuous' | 'reverse' | 'shuffle';
  repeatOne: boolean;
  durationSec?: number;
  completed?: boolean;
}

export function sendWatchEvent(payload: WatchEventPayload): void {
  fetch(`${API_BASE}/api/watch-event`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
    keepalive: true,
  }).catch(() => {
    // Best-effort telemetry: never disrupt playback
  });
}
