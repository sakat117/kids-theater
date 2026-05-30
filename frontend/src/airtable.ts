import { db, type Video, type TagCategory } from './db';


export interface AirtableConfig {
  token: string;
  baseId: string;
  tableName: string;
}

// User-provided defaults
const DEFAULT_CONFIG: AirtableConfig = {
  token: 'REDACTED_AIRTABLE_PAT',
  baseId: 'appREDACTED_MOVIES',
  tableName: 'movie_list'
};

// Initialize localStorage with defaults if empty
if (!localStorage.getItem('yt_airtable_token')) {
  localStorage.setItem('yt_airtable_token', DEFAULT_CONFIG.token);
  localStorage.setItem('yt_airtable_base_id', DEFAULT_CONFIG.baseId);
  localStorage.setItem('yt_airtable_table_name', DEFAULT_CONFIG.tableName);
}

export function getConfig(): AirtableConfig | null {
  const token = localStorage.getItem('yt_airtable_token') || '';
  const baseId = localStorage.getItem('yt_airtable_base_id') || '';
  const tableName = localStorage.getItem('yt_airtable_table_name') || '';

  if (!token || !baseId || !tableName) {
    return null;
  }

  return { token, baseId, tableName };
}

export function isAirtableEnabled(): boolean {
  return getConfig() !== null;
}

// Fetch all records from Airtable (with pagination support)
export async function fetchAirtableRecords(): Promise<any[]> {
  const config = getConfig();
  if (!config) throw new Error('Airtable is not configured');

  let records: any[] = [];
  let offset = '';
  const urlBase = `https://api.airtable.com/v0/${config.baseId}/${encodeURIComponent(config.tableName)}`;

  do {
    const url = offset ? `${urlBase}?offset=${offset}` : urlBase;
    const response = await fetch(url, {
      headers: {
        'Authorization': `Bearer ${config.token}`,
        'Content-Type': 'application/json'
      }
    });

    if (!response.ok) {
      const errText = await response.text();
      throw new Error(`Airtable fetch failed: ${response.status} ${response.statusText} - ${errText}`);
    }

    const data = await response.json();
    records = records.concat(data.records || []);
    offset = data.offset || '';
  } while (offset);

  return records;
}

// Create a record on Airtable
export async function createAirtableRecord(video: Video): Promise<string> {
  const config = getConfig();
  if (!config) throw new Error('Airtable is not configured');

  const url = `https://api.airtable.com/v0/${config.baseId}/${encodeURIComponent(config.tableName)}`;
  const response = await fetch(url, {
    method: 'POST',
    headers: {
      'Authorization': `Bearer ${config.token}`,
      'Content-Type': 'application/json'
    },
    body: JSON.stringify({
      fields: {
        id: video.id,
        title: video.title,
        tags: video.tags || [],
        createdAt: new Date(video.createdAt).toISOString()
      },
      typecast: true
    })
  });

  if (!response.ok) {
    const errText = await response.text();
    throw new Error(`Airtable create failed: ${response.status} - ${errText}`);
  }

  const data = await response.json();
  return data.id; // Return the Airtable record ID (rec...)
}

// Update a record on Airtable
export async function updateAirtableRecord(airtableRecordId: string, fields: Partial<Video>): Promise<void> {
  const config = getConfig();
  if (!config) throw new Error('Airtable is not configured');

  const url = `https://api.airtable.com/v0/${config.baseId}/${encodeURIComponent(config.tableName)}/${airtableRecordId}`;
  
  const updateFields: any = {};
  if (fields.title !== undefined) updateFields.title = fields.title;
  if (fields.tags !== undefined) updateFields.tags = fields.tags;
  if (fields.createdAt !== undefined) {
    updateFields.createdAt = new Date(fields.createdAt).toISOString();
  }

  const response = await fetch(url, {
    method: 'PATCH',
    headers: {
      'Authorization': `Bearer ${config.token}`,
      'Content-Type': 'application/json'
    },
    body: JSON.stringify({
      fields: updateFields,
      typecast: true
    })
  });

  if (!response.ok) {
    const errText = await response.text();
    throw new Error(`Airtable update failed: ${response.status} - ${errText}`);
  }
}

// Delete a record from Airtable
export async function deleteAirtableRecord(airtableRecordId: string): Promise<void> {
  const config = getConfig();
  if (!config) throw new Error('Airtable is not configured');

  const url = `https://api.airtable.com/v0/${config.baseId}/${encodeURIComponent(config.tableName)}/${airtableRecordId}`;
  const response = await fetch(url, {
    method: 'DELETE',
    headers: {
      'Authorization': `Bearer ${config.token}`
    }
  });

  if (!response.ok && response.status !== 404) { // Ignore if already deleted
    const errText = await response.text();
    throw new Error(`Airtable delete failed: ${response.status} - ${errText}`);
  }
}

// Helper to find a record ID on Airtable using filterByFormula (fallback for offline additions that lack record ID)
export async function findAirtableRecordIdByVideoId(videoId: string): Promise<string | null> {
  const config = getConfig();
  if (!config) throw new Error('Airtable is not configured');

  const formula = `id='${videoId}'`;
  const url = `https://api.airtable.com/v0/${config.baseId}/${encodeURIComponent(config.tableName)}?filterByFormula=${encodeURIComponent(formula)}`;

  const response = await fetch(url, {
    headers: {
      'Authorization': `Bearer ${config.token}`
    }
  });

  if (!response.ok) return null;
  const data = await response.json();
  if (data.records && data.records.length > 0) {
    return data.records[0].id;
  }
  return null;
}

// Bidirectional Synchronization Engine
export async function syncWithAirtable(): Promise<{ added: number; updated: number; deleted: number; pushed: number; tagCategoriesSynced: number; tagCategoriesError?: string }> {
  if (!isAirtableEnabled()) {
    return { added: 0, updated: 0, deleted: 0, pushed: 0, tagCategoriesSynced: 0 };
  }

  // 1. Fetch all records from Airtable
  const airtableRecords = await fetchAirtableRecords();
  const airtableRecordMap = new Map<string, any>(); // Map by YouTube Video ID
  const airtableRecordIdSet = new Set<string>(); // Set of all Airtable record.id

  for (const record of airtableRecords) {
    const fields = record.fields;
    const yId = fields.id;
    if (yId) {
      airtableRecordMap.set(yId, record);
    }
    airtableRecordIdSet.add(record.id);
  }

  let added = 0;
  let updated = 0;
  let deleted = 0;
  let pushed = 0;

  // 2. Fetch all local videos from IndexedDB
  const localVideos = await db.videos.toArray();
  const localVideoMap = new Map<string, Video>();
  for (const v of localVideos) {
    localVideoMap.set(v.id, v);
  }

  // 3. Process Airtable records -> Local IndexedDB
  for (const [yId, record] of airtableRecordMap.entries()) {
    const fields = record.fields;
    const title = fields.title || '無題の動画';
    
    // Parse tags safely
    let tags: string[] = [];
    if (Array.isArray(fields.tags)) {
      tags = fields.tags;
    } else if (typeof fields.tags === 'string') {
      tags = (fields.tags as string).split(',').map((t: string) => t.trim()).filter(Boolean);
    }

    // Parse createdAt safely
    let createdAt = Date.now();
    if (fields.createdAt !== undefined) {
      if (typeof fields.createdAt === 'number') {
        createdAt = fields.createdAt;
      } else if (typeof fields.createdAt === 'string') {
        createdAt = Date.parse(fields.createdAt) || Date.now();
      }
    }

    const localVideo = localVideoMap.get(yId);

    if (!localVideo) {
      // Add new video from Airtable to Local
      await db.videos.put({
        id: yId,
        title,
        tags,
        createdAt,
        airtableRecordId: record.id
      });
      added++;
    } else {
      // Local exists, compare and update if different
      const hasChanged = 
        localVideo.title !== title ||
        JSON.stringify(localVideo.tags) !== JSON.stringify(tags) ||
        localVideo.airtableRecordId !== record.id;

      if (hasChanged) {
        await db.videos.put({
          ...localVideo,
          title,
          tags,
          airtableRecordId: record.id
        });
        updated++;
      }
    }
  }

  // 4. Process Local -> Airtable Sync (Upload new / Delete removed)
  for (const localVideo of localVideos) {
    // If it has no airtableRecordId, it was added locally (offline / new config)
    if (!localVideo.airtableRecordId) {
      // Double check if it exists on Airtable by YouTube ID first to avoid duplicate records
      let recordId = await findAirtableRecordIdByVideoId(localVideo.id);
      if (!recordId) {
        // Create on Airtable
        recordId = await createAirtableRecord(localVideo);
      }
      
      // Save the airtable record ID locally
      await db.videos.put({
        ...localVideo,
        airtableRecordId: recordId
      });
      pushed++;
    } else {
      // It has an airtableRecordId, check if it was deleted on Airtable
      if (!airtableRecordIdSet.has(localVideo.airtableRecordId)) {
        // It was deleted on Airtable, so delete it locally
        await db.videos.delete(localVideo.id);
        deleted++;
      }
    }
  }

  // 5. Sync Tag Categories
  let tagCategoriesSynced = 0;
  let tagCategoriesError: string | undefined;
  try {
    tagCategoriesSynced = await syncTagCategories();
  } catch (e: any) {
    console.error('Failed to sync tag categories during syncWithAirtable:', e);
    tagCategoriesError = e.message || 'Unknown error';
  }

  return { added, updated, deleted, pushed, tagCategoriesSynced, tagCategoriesError };
}

// Fetch all tag category mappings from kids-theater-master table
export async function fetchTagCategories(): Promise<TagCategory[]> {
  const config = getConfig();
  if (!config) throw new Error('Airtable is not configured');

  const token = config.token;
  const baseId = localStorage.getItem('yt_airtable_master_base_id') || 'appREDACTED_MASTER';
  const tableName = localStorage.getItem('yt_airtable_master_table_name') || 'kids-theater-master';

  let records: any[] = [];
  let offset = '';
  const urlBase = `https://api.airtable.com/v0/${baseId}/${encodeURIComponent(tableName)}`;

  do {
    const url = offset ? `${urlBase}?offset=${offset}` : urlBase;
    const response = await fetch(url, {
      headers: {
        'Authorization': `Bearer ${token}`,
        'Content-Type': 'application/json'
      }
    });

    if (!response.ok) {
      const errText = await response.text();
      throw new Error(`Airtable tag categories fetch failed: ${response.status} ${response.statusText} - ${errText}`);
    }

    const data = await response.json();
    records = records.concat(data.records || []);
    offset = data.offset || '';
  } while (offset);

  return records.map(record => {
    const fields = record.fields;
    const tag = safeString(fields.tag);
    const category = safeString(fields.category);
    return { tag, category };
  }).filter(item => item.tag && item.category);
}

// Helper to extract a clean string from any Airtable field type (handles string, array, objects)
function safeString(val: any): string {
  if (val === undefined || val === null) {
    return '';
  }
  if (Array.isArray(val)) {
    return val.length > 0 ? safeString(val[0]) : '';
  }
  if (typeof val === 'object') {
    return val.name ? safeString(val.name) : JSON.stringify(val);
  }
  return String(val).trim();
}

// Synchronize tag categories from Airtable to local IndexedDB
export async function syncTagCategories(): Promise<number> {
  if (!isAirtableEnabled()) {
    return 0;
  }
  const records = await fetchTagCategories();
  
  await db.tagCategories.clear();
  if (records.length > 0) {
    await db.tagCategories.bulkPut(records);
  }
  return records.length;
}

// Push distinct local video tags to Airtable master table, adding missing ones with category set to empty
export async function pushLocalTagsToAirtable(): Promise<{ checked: number; added: number; addedTags: string[] }> {
  if (!isAirtableEnabled()) {
    throw new Error('Airtable is not configured');
  }

  const config = getConfig()!;
  const token = config.token;
  const baseId = localStorage.getItem('yt_airtable_master_base_id') || 'appREDACTED_MASTER';
  const tableName = localStorage.getItem('yt_airtable_master_table_name') || 'kids-theater-master';

  // 1. Get all distinct tags from local videos
  const videos = await db.videos.toArray();
  const localTagsSet = new Set<string>();
  for (const v of videos) {
    if (v.tags && Array.isArray(v.tags)) {
      for (const t of v.tags) {
        const clean = t.trim();
        if (clean) {
          localTagsSet.add(clean);
        }
      }
    }
  }
  const localTags = Array.from(localTagsSet);

  if (localTags.length === 0) {
    return { checked: 0, added: 0, addedTags: [] };
  }

  // 2. Fetch all existing master tags from Airtable (ignoring if they have category or not)
  let existingRecords: any[] = [];
  let offset = '';
  const urlBase = `https://api.airtable.com/v0/${baseId}/${encodeURIComponent(tableName)}`;

  do {
    const url = offset ? `${urlBase}?offset=${offset}` : urlBase;
    const response = await fetch(url, {
      headers: {
        'Authorization': `Bearer ${token}`,
        'Content-Type': 'application/json'
      }
    });

    if (!response.ok) {
      const errText = await response.text();
      throw new Error(`Airtable master tags fetch failed: ${response.status} - ${errText}`);
    }

    const data = await response.json();
    existingRecords = existingRecords.concat(data.records || []);
    offset = data.offset || '';
  } while (offset);

  const existingTagsSet = new Set<string>();
  for (const record of existingRecords) {
    const tag = safeString(record.fields.tag);
    if (tag) {
      existingTagsSet.add(tag.toLowerCase());
    }
  }

  // 3. Find missing tags (case-insensitive check)
  const tagsToAdd = localTags.filter(tag => !existingTagsSet.has(tag.toLowerCase()));

  if (tagsToAdd.length === 0) {
    return { checked: localTags.length, added: 0, addedTags: [] };
  }

  // 4. Create missing tags in batches of 10
  const url = `https://api.airtable.com/v0/${baseId}/${encodeURIComponent(tableName)}`;
  const addedTags: string[] = [];

  for (let i = 0; i < tagsToAdd.length; i += 10) {
    const chunk = tagsToAdd.slice(i, i + 10);
    const recordsPayload = chunk.map(tag => ({
      fields: {
        tag: tag,
        category: '' // category must be empty
      }
    }));

    const response = await fetch(url, {
      method: 'POST',
      headers: {
        'Authorization': `Bearer ${token}`,
        'Content-Type': 'application/json'
      },
      body: JSON.stringify({
        records: recordsPayload,
        typecast: true
      })
    });

    if (!response.ok) {
      const errText = await response.text();
      throw new Error(`Airtable tag creation failed: ${response.status} - ${errText}`);
    }

    addedTags.push(...chunk);

    if (tagsToAdd.length > i + 10) {
      await new Promise(resolve => setTimeout(resolve, 250)); // wait to respect rate limit
    }
  }

  // 5. Synchronize local tagCategories from Airtable to keep local cache updated
  try {
    await syncTagCategories();
  } catch (err) {
    console.error('Failed to sync tag categories after pushing tags:', err);
  }

  return { checked: localTags.length, added: addedTags.length, addedTags };
}


