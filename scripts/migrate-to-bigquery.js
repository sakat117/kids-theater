/**
 * Airtable → BigQuery Migration Script
 *
 * 1. Creates BigQuery dataset & tables
 * 2. Fetches all data from Airtable
 * 3. Loads data into BigQuery
 *
 * Usage:
 *   node scripts/migrate-to-bigquery.js
 *
 * Prerequisites:
 *   - gcloud auth application-default login
 *   - Or set GOOGLE_APPLICATION_CREDENTIALS
 *   - npm install @google-cloud/bigquery
 */

import { BigQuery } from '@google-cloud/bigquery';

// ---- Configuration ----
const DATASET_ID = 'kids_theater';
const PROJECT_ID = process.env.GOOGLE_CLOUD_PROJECT || '';
const REGION = 'asia-northeast1'; // Tokyo

const AIRTABLE_TOKEN = 'REDACTED_AIRTABLE_PAT';
const MOVIES_BASE_ID = 'appREDACTED_MOVIES';
const MOVIES_TABLE = 'movie_list';
const MASTER_BASE_ID = 'appREDACTED_MASTER';
const MASTER_TABLE = 'tag_master';

// ---- Helpers ----
async function fetchAirtableAll(baseId, tableName) {
  const all = [];
  let offset = '';
  const urlBase = `https://api.airtable.com/v0/${baseId}/${encodeURIComponent(tableName)}`;
  do {
    const url = offset ? `${urlBase}?offset=${offset}` : urlBase;
    const resp = await fetch(url, {
      headers: {
        Authorization: `Bearer ${AIRTABLE_TOKEN}`,
        'Content-Type': 'application/json',
      },
    });
    if (!resp.ok) {
      const t = await resp.text();
      throw new Error(`Airtable fetch ${baseId}/${tableName}: ${resp.status} - ${t}`);
    }
    const data = await resp.json();
    all.push(...(data.records || []));
    offset = data.offset || '';
  } while (offset);
  return all;
}

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

// ---- Main ----
async function main() {
  if (!PROJECT_ID) {
    console.error('ERROR: GOOGLE_CLOUD_PROJECT env var is required');
    console.error('Set it via: export GOOGLE_CLOUD_PROJECT=your-project-id');
    process.exit(1);
  }

  console.log(`Project: ${PROJECT_ID}`);
  console.log(`Dataset: ${DATASET_ID}\n`);

  const bq = new BigQuery({ projectId: PROJECT_ID, location: REGION });

  // 1. Create dataset
  const [dataset] = await bq.createDataset(DATASET_ID, { location: REGION }).catch(async (err) => {
    if (err.code === 409) {
      console.log(`Dataset ${DATASET_ID} already exists, reusing.`);
      return [bq.dataset(DATASET_ID)];
    }
    throw err;
  });
  console.log(`✅ Dataset: ${PROJECT_ID}.${DATASET_ID}`);

  // 2. Create videos table
  const videosSchema = [
    { name: 'video_id', type: 'STRING', mode: 'REQUIRED', description: 'YouTube video ID (11 chars)' },
    { name: 'title', type: 'STRING', mode: 'REQUIRED', description: 'Video title' },
    { name: 'tags', type: 'STRING', mode: 'REPEATED', description: 'Tags array' },
    { name: 'created_at', type: 'TIMESTAMP', mode: 'REQUIRED', description: 'Creation timestamp' },
  ];

  await dataset.createTable('videos', { schema: videosSchema }).catch(async (err) => {
    if (err.code === 409) {
      console.log('Table videos already exists, skipping create.');
      return;
    }
    throw err;
  });
  console.log('✅ Table: videos');

  // 3. Create tag_categories table
  const tagSchema = [
    { name: 'tag', type: 'STRING', mode: 'REQUIRED', description: 'Tag name (primary key)' },
    { name: 'category', type: 'STRING', mode: 'REQUIRED', description: 'Category name' },
  ];

  await dataset.createTable('tag_categories', { schema: tagSchema }).catch(async (err) => {
    if (err.code === 409) {
      console.log('Table tag_categories already exists, skipping create.');
      return;
    }
    throw err;
  });
  console.log('✅ Table: tag_categories');

  // 4. Fetch from Airtable
  console.log('\n--- Fetching from Airtable ---');
  const moviesRaw = await fetchAirtableAll(MOVIES_BASE_ID, MOVIES_TABLE);
  console.log(`Fetched ${moviesRaw.length} movie records`);

  const tagsRaw = await fetchAirtableAll(MASTER_BASE_ID, MASTER_TABLE);
  console.log(`Fetched ${tagsRaw.length} tag master records\n`);

  // 5. Transform movies for BigQuery
  const moviesRows = moviesRaw.map((r) => {
    const f = r.fields;
    return {
      video_id: f.id || '',
      title: f.title || '無題の動画',
      tags: Array.isArray(f.tags) ? f.tags : [],
      created_at: f.createdAt
        ? new Date(f.createdAt).toISOString()
        : r.createdTime
        ? new Date(r.createdTime).toISOString()
        : new Date().toISOString(),
    };
  });

  // 6. Transform tags for BigQuery
  const tagRows = tagsRaw.map((r) => {
    const f = r.fields;
    const raw = f.category;
    let category = '';
    if (Array.isArray(raw)) category = raw[0] || '';
    else if (typeof raw === 'string') category = raw;
    else category = 'その他';
    return {
      tag: (f.tag || '').trim(),
      category: category.trim(),
    };
  }).filter((r) => r.tag && r.category);

  // 7. Load into BigQuery (batch insert)
  console.log('--- Loading data into BigQuery ---');

  if (moviesRows.length > 0) {
    // Insert in batches of 500
    for (let i = 0; i < moviesRows.length; i += 500) {
      const batch = moviesRows.slice(i, i + 500);
      await dataset.table('videos').insert(batch);
      console.log(`  videos: inserted ${i + batch.length}/${moviesRows.length}`);
      if (i + 500 < moviesRows.length) await sleep(500);
    }
  }

  if (tagRows.length > 0) {
    for (let i = 0; i < tagRows.length; i += 500) {
      const batch = tagRows.slice(i, i + 500);
      await dataset.table('tag_categories').insert(batch);
      console.log(`  tag_categories: inserted ${i + batch.length}/${tagRows.length}`);
      if (i + 500 < tagRows.length) await sleep(500);
    }
  }

  console.log('\n🎉 Migration complete!');
  console.log(`   ${PROJECT_ID}.${DATASET_ID}.videos: ${moviesRows.length} rows`);
  console.log(`   ${PROJECT_ID}.${DATASET_ID}.tag_categories: ${tagRows.length} rows`);
}

main().catch((err) => {
  console.error('Migration failed:', err);
  process.exit(1);
});
