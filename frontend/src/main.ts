import { type Video } from './db';
import {
  isSyncEnabled,
  probeBackendStatus,
  syncWithServer,
  sendWatchEvent,
  type WatchEventPayload,
  type WatchTagDetail
} from './api';
import {
  migrateAndSeedDb,
  getVideos,
  getTagCategories,
  addVideo,
  deleteVideo,
  updateVideo
} from './videoService';
import { extractVideoId } from './utils/youtube';
import { parseTags } from './utils/tagParser';
import { escapeHtml } from './utils/html';

export {};

declare global {
  interface Window {
    YT: any;
    onYouTubeIframeAPIReady?: () => void;
  }
}

// State
let videos: Video[] = [];
let allUniqueTags: string[] = [];
let activeTagFilters: string[] = [];
let activeCategoryFilter: string = 'すべて';
let searchKeyword: string = '';
let editingVideoId: string | null = null;

// Continuous playback & playback mode state
type PlaybackOrder = 'normal' | 'reverse' | 'shuffle';

let continuousMode: boolean = false;
let playbackOrder: PlaybackOrder = 'normal';
let repeatOne: boolean = false;
let basePlaylist: Video[] = [];
let playlist: Video[] = [];
let playlistIndex: number = -1;
let currentVideo: Video | null = null;
let ytPlayer: any = null;
let ytApiPromise: Promise<void> | null = null;
let playlistWatchdog: number | null = null;
let advancingPlaylist: boolean = false;

interface ActiveWatchSession {
  watchId: string;
  video: Video;
  startedAt: number;
  playbackMode: WatchEventPayload['playbackMode'];
  repeatOne: boolean;
  tagDetails: WatchTagDetail[];
}
let activeWatchSession: ActiveWatchSession | null = null;

// Hierarchical tag category mappings
const tagToCategoryMap = new Map<string, string>(); // tag -> category
const categoryToTagsMap = new Map<string, string[]>(); // category -> tags
let allCategories: string[] = []; // List of all active categories

// Edit state
let editingVideoForModal: Video | null = null;

let appTitle: string = localStorage.getItem('yt_safe_title') || 'キッズシアター';
let currentPin: string = localStorage.getItem('yt_safe_pin') || '0000';

const appTitleEl = document.getElementById('app-title');
const titleInput = document.getElementById('title-input') as HTMLInputElement | null;
const videoGrid = document.getElementById('video-grid');
const playerOverlay = document.getElementById('player-overlay');
const playerIframe = document.getElementById('player-iframe') as HTMLIFrameElement | null;
const pinModal = document.getElementById('pin-modal');
const settingsModal = document.getElementById('settings-modal');
const pinInput = document.getElementById('pin-input') as HTMLInputElement | null;
const pinError = document.getElementById('pin-error');
const newPinInput = document.getElementById('new-pin-input') as HTMLInputElement | null;
const videoUrlInput = document.getElementById('video-url-input') as HTMLInputElement | null;
const videoTitleInput = document.getElementById('video-title-input') as HTMLInputElement | null;
const videoTagsInput = document.getElementById('video-tags-input') as HTMLInputElement | null;
const settingsVideoList = document.getElementById('settings-video-list');
const categoryFilterListEl = document.getElementById('category-filter-list');
const tagFilterDropdownEl = document.getElementById('tag-filter-dropdown');
const tagFilterListEl = document.getElementById('tag-filter-list');
const tagClearBtn = document.getElementById('tag-clear-btn') as HTMLButtonElement | null;
const searchInput = document.getElementById('search-input') as HTMLInputElement | null;
const searchClearBtn = document.getElementById('search-clear-btn') as HTMLButtonElement | null;
const playControls = document.getElementById('play-controls');
const playAllBtn = document.getElementById('play-all-btn') as HTMLButtonElement | null;
const playReverseBtn = document.getElementById('play-reverse-btn') as HTMLButtonElement | null;
const playShuffleBtn = document.getElementById('play-shuffle-btn') as HTMLButtonElement | null;
const playerPlaylistBar = document.getElementById('player-playlist-bar');
const playerPlaylistTitle = document.getElementById('player-playlist-title');
const playerPlaylistPosition = document.getElementById('player-playlist-position');
const playerPrevBtn = document.getElementById('player-prev-btn') as HTMLButtonElement | null;
const playerNextBtn = document.getElementById('player-next-btn') as HTMLButtonElement | null;
const playerRepeatBtn = document.getElementById('player-repeat-btn') as HTMLButtonElement | null;
const playerReverseToggleBtn = document.getElementById('player-reverse-toggle-btn') as HTMLButtonElement | null;
const playerShuffleToggleBtn = document.getElementById('player-shuffle-toggle-btn') as HTMLButtonElement | null;

// Edit Video Modal DOM Selections
const editVideoModal = document.getElementById('edit-video-modal');
const editVideoTitleInput = document.getElementById('edit-video-title-input') as HTMLInputElement | null;
const editVideoTagsInput = document.getElementById('edit-video-tags-input') as HTMLInputElement | null;
const saveVideoEditBtn = document.getElementById('save-video-edit-btn');
const cancelEditBtn = document.getElementById('cancel-edit-btn');

const headerSyncBtn = document.getElementById('header-sync-btn') as HTMLButtonElement | null;

// Init
if (appTitleEl) appTitleEl.textContent = appTitle;
if (titleInput) titleInput.value = appTitle;

function updateHeaderSyncBtnVisibility(): void {
  const syncEnabled = isSyncEnabled();
  if (headerSyncBtn) {
    headerSyncBtn.style.display = syncEnabled ? 'inline-flex' : 'none';
  }
}
updateHeaderSyncBtnVisibility();

initDb().catch(err => console.error('Database initialization failed:', err));

// Sync Trigger Helper
async function triggerSync(): Promise<any> {
  const syncEnabled = isSyncEnabled();
  if (!syncEnabled) return;

  if (headerSyncBtn) {
    headerSyncBtn.classList.add('syncing');
    headerSyncBtn.title = '同期中...';
  }
  try {
    const res = await syncWithServer();
    const nowStr = new Date().toLocaleTimeString();
    if (headerSyncBtn) headerSyncBtn.title = `同期完了 (${nowStr})`;
    await loadVideos();
    return res;
  } catch (err) {
    console.error('Sync failed:', err);
    if (headerSyncBtn) headerSyncBtn.title = '同期失敗';
    throw err;
  } finally {
    if (headerSyncBtn) headerSyncBtn.classList.remove('syncing');
  }
}

// Database Initialization & Seeding
async function initDb(): Promise<void> {
  await probeBackendStatus();
  updateHeaderSyncBtnVisibility();

  await migrateAndSeedDb();
  await loadVideos();

  // Automatically pull the latest data from the remote database on startup
  if (isSyncEnabled()) {
    try {
      await triggerSync();
    } catch (err) {
      console.error('Startup sync failed:', err);
    }
  }
}

// Load tag categories mapping from IndexedDB
async function loadTagCategories(): Promise<void> {
  try {
    const list = await getTagCategories();
    tagToCategoryMap.clear();
    list.forEach(item => {
      tagToCategoryMap.set(item.tag, item.category);
    });
  } catch (err) {
    console.error('Failed to load tag categories from DB:', err);
  }
}

// Load Videos and Tags from DB
async function loadVideos(): Promise<void> {
  try {
    await loadTagCategories();

    videos = await getVideos();
    
    // Extract unique tags
    const tagsSet = new Set<string>();
    videos.forEach(v => {
      if (v.tags) {
        v.tags.forEach(t => tagsSet.add(t));
      }
    });
    allUniqueTags = Array.from(tagsSet).sort();

    // Organize categories
    categoryToTagsMap.clear();
    const categoriesSet = new Set<string>();

    allUniqueTags.forEach(tag => {
      const category = tagToCategoryMap.get(tag) || 'その他';
      categoriesSet.add(category);

      if (!categoryToTagsMap.has(category)) {
        categoryToTagsMap.set(category, []);
      }
      categoryToTagsMap.get(category)!.push(tag);
    });

    // Sort categories, making sure 'その他' comes last
    allCategories = Array.from(categoriesSet).sort((a, b) => {
      if (a === 'その他') return 1;
      if (b === 'その他') return -1;
      return a.localeCompare(b, 'ja');
    });

    renderCategoryFilters();
    renderTagFilters();
    renderGrid();
    renderSettingsList();
  } catch (err) {
    console.error('Failed to load videos:', err);
  }
}

// Render Category Filters
function renderCategoryFilters(): void {
  if (!categoryFilterListEl) return;
  categoryFilterListEl.innerHTML = '';

  // "All" category button
  const allBtn = document.createElement('button');
  allBtn.className = `category-btn ${activeCategoryFilter === 'すべて' ? 'active' : ''}`;
  allBtn.textContent = 'すべて';
  allBtn.addEventListener('click', () => {
    activeCategoryFilter = 'すべて';
    activeTagFilters = [];
    updateCategoryActiveStates();
    
    // Close the accordion
    if (tagFilterDropdownEl) {
      tagFilterDropdownEl.classList.remove('open');
    }
    
    renderCategoryFilters(); // Re-render categories to reset count badges
    renderGrid();
  });
  categoryFilterListEl.appendChild(allBtn);

  // Category buttons
  allCategories.forEach(category => {
    const btn = document.createElement('button');
    btn.className = `category-btn ${activeCategoryFilter === category ? 'active' : ''}`;
    
    // Append selected tags count in this category as a badge
    const subTags = categoryToTagsMap.get(category) || [];
    const selectedCount = activeTagFilters.filter(t => subTags.includes(t)).length;
    if (selectedCount > 0) {
      btn.textContent = `${category} (${selectedCount})`;
    } else {
      btn.textContent = category;
    }
    
    btn.addEventListener('click', () => {
      if (activeCategoryFilter === category) {
        // Toggle off if clicking the already selected category
        activeCategoryFilter = 'すべて';
        activeTagFilters = [];
        if (tagFilterDropdownEl) {
          tagFilterDropdownEl.classList.remove('open');
        }
      } else {
        activeCategoryFilter = category;
        // DO NOT reset activeTagFilters here so selections are preserved across categories!
        
        renderTagFilters();
        
        // Open the accordion
        if (tagFilterDropdownEl) {
          tagFilterDropdownEl.classList.add('open');
        }
      }
      
      updateCategoryActiveStates();
      renderCategoryFilters(); // Re-render categories to update count badges
      renderGrid();
    });
    categoryFilterListEl.appendChild(btn);
  });
}

function updateCategoryActiveStates(): void {
  if (!categoryFilterListEl) return;
  const buttons = categoryFilterListEl.querySelectorAll('.category-btn');
  buttons.forEach(btn => {
    if (btn.textContent === activeCategoryFilter) {
      btn.classList.add('active');
    } else {
      btn.classList.remove('active');
    }
  });
}

// Render Tag Filters within the selected category
function renderTagFilters(): void {
  if (!tagFilterListEl) return;
  tagFilterListEl.innerHTML = '';

  if (activeCategoryFilter === 'すべて') {
    return;
  }

  const subTags = categoryToTagsMap.get(activeCategoryFilter) || [];

  // Calculate filtered subTags based on active tag filters from OTHER categories
  const otherCategoryActiveTags = activeTagFilters.filter(t => {
    const cat = tagToCategoryMap.get(t) || 'その他';
    return cat !== activeCategoryFilter;
  });

  let availableTags = new Set<string>();
  if (otherCategoryActiveTags.length > 0) {
    const selectedByGroup = new Map<string, string[]>();
    otherCategoryActiveTags.forEach(tag => {
      const cat = tagToCategoryMap.get(tag) || 'その他';
      if (!selectedByGroup.has(cat)) {
        selectedByGroup.set(cat, []);
      }
      selectedByGroup.get(cat)!.push(tag);
    });

    const matchingVideos = videos.filter(v => {
      let matches = true;
      selectedByGroup.forEach(selectedTags => {
        const hasMatchInGroup = v.tags && v.tags.some(t => selectedTags.includes(t));
        if (!hasMatchInGroup) {
          matches = false;
        }
      });
      return matches;
    });

    matchingVideos.forEach(v => {
      if (v.tags) {
        v.tags.forEach(t => availableTags.add(t));
      }
    });
  }

  const tagsToShow = subTags.filter(tag => {
    if (otherCategoryActiveTags.length === 0) return true;
    return availableTags.has(tag) || activeTagFilters.includes(tag);
  });

  const hasActiveTagInCurrentCategory = subTags.some(tag => activeTagFilters.includes(tag));

  // "All within category" button
  const allBtn = document.createElement('button');
  allBtn.className = `tag-btn ${!hasActiveTagInCurrentCategory ? 'active' : ''}`;
  allBtn.textContent = 'すべて';
  allBtn.addEventListener('click', () => {
    // Clear only active tags for the CURRENT category
    activeTagFilters = activeTagFilters.filter(t => !subTags.includes(t));
    updateTagActiveStates();
    renderCategoryFilters();
    renderGrid();
  });
  tagFilterListEl.appendChild(allBtn);

  // Dynamic tag buttons for the current category
  tagsToShow.forEach(tag => {
    const btn = document.createElement('button');
    btn.className = `tag-btn ${activeTagFilters.includes(tag) ? 'active' : ''}`;
    btn.textContent = tag;
    btn.addEventListener('click', () => {
      if (activeTagFilters.includes(tag)) {
        activeTagFilters = activeTagFilters.filter(t => t !== tag);
      } else {
        activeTagFilters.push(tag);
      }
      updateTagActiveStates();
      renderCategoryFilters();
      renderGrid();
    });
    tagFilterListEl.appendChild(btn);
  });

  updateTagClearBtnVisibility();
}

function updateTagClearBtnVisibility(): void {
  if (tagClearBtn) {
    if (activeTagFilters.length > 0) {
      tagClearBtn.classList.add('visible');
    } else {
      tagClearBtn.classList.remove('visible');
    }
  }
}

function updateTagActiveStates(): void {
  if (!tagFilterListEl) return;
  const buttons = tagFilterListEl.querySelectorAll('.tag-btn');
  const subTags = categoryToTagsMap.get(activeCategoryFilter) || [];
  const hasActiveTagInCurrentCategory = subTags.some(tag => activeTagFilters.includes(tag));

  buttons.forEach(btn => {
    const text = btn.textContent || '';
    if (text === 'すべて') {
      if (!hasActiveTagInCurrentCategory) {
        btn.classList.add('active');
      } else {
        btn.classList.remove('active');
      }
    } else {
      if (activeTagFilters.includes(text)) {
        btn.classList.add('active');
      } else {
        btn.classList.remove('active');
      }
    }
  });

  updateTagClearBtnVisibility();
}

// Common filter logic (used by grid rendering and continuous playback)
function getFilteredVideos(): Video[] {
  return videos.filter(v => {
    let matchesTag = true;
    if (activeTagFilters.length === 0) {
      if (activeCategoryFilter === 'すべて') {
        matchesTag = true;
      } else {
        const tagsInCurrentCategory = categoryToTagsMap.get(activeCategoryFilter) || [];
        matchesTag = v.tags && v.tags.some(t => tagsInCurrentCategory.includes(t));
      }
    } else {
      // Group selected tags by their category
      const selectedByGroup = new Map<string, string[]>();
      activeTagFilters.forEach(tag => {
        const cat = tagToCategoryMap.get(tag) || 'その他';
        if (!selectedByGroup.has(cat)) {
          selectedByGroup.set(cat, []);
        }
        selectedByGroup.get(cat)!.push(tag);
      });

      // AND condition between categories, OR condition within each category group
      selectedByGroup.forEach(selectedTags => {
        const hasMatchInGroup = v.tags && v.tags.some(t => selectedTags.includes(t));
        if (!hasMatchInGroup) {
          matchesTag = false;
        }
      });
    }
    
    const normalizedKeyword = searchKeyword.toLowerCase().trim();
    const matchesSearch = !normalizedKeyword || 
      v.title.toLowerCase().includes(normalizedKeyword) || 
      (v.tags && v.tags.some(t => t.toLowerCase().includes(normalizedKeyword)));
      
    return matchesTag && matchesSearch;
  });
}

// Render Main Grid
function renderGrid(): void {
  if (!videoGrid) return;
  videoGrid.innerHTML = '';
  
  const filtered = getFilteredVideos();

  updatePlayAllBtn(filtered.length);

  if (filtered.length === 0) {
    videoGrid.innerHTML = '<div class="empty-state">該当する動画が見つかりません。</div>';
    return;
  }

  filtered.forEach((v) => {
    const card = document.createElement('div');
    card.className = 'card';
    card.addEventListener('click', () => openPlayer(v.id));
    
    const thumbUrl = `https://img.youtube.com/vi/${v.id}/mqdefault.jpg`;
    
    const tagBadgesHtml = v.tags && v.tags.length > 0 
      ? `<div class="card-tags">${v.tags.map(t => `<span class="card-tag">${escapeHtml(t)}</span>`).join('')}</div>`
      : '';
    
    card.innerHTML = `
      <div class="thumbnail" style="background-image: url('${thumbUrl}')">
        <button class="card-edit-trigger" title="編集する">
          <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><path d="M12 20h9"></path><path d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z"></path></svg>
        </button>
        <div class="play-icon">
          <svg viewBox="0 0 24 24"><path d="M8 5v14l11-7z"/></svg>
        </div>
      </div>
      <div class="card-info">
        <h3 class="card-title">${escapeHtml(v.title)}</h3>
        ${tagBadgesHtml}
      </div>
    `;
    
    // Bind click handler specifically to edit trigger with stopPropagation
    const editTrigger = card.querySelector('.card-edit-trigger');
    if (editTrigger) {
      editTrigger.addEventListener('pointerdown', (e) => {
        e.preventDefault();
        e.stopPropagation(); // Avoid playing the video
        openEditVideoModal(v);
      });
    }

    videoGrid.appendChild(card);
  });
}

// Player Logic
function loadYouTubeApi(): Promise<void> {
  if (ytApiPromise) return ytApiPromise;
  ytApiPromise = new Promise<void>((resolve, reject) => {
    const prev = window.onYouTubeIframeAPIReady;
    window.onYouTubeIframeAPIReady = () => {
      if (prev) prev();
      resolve();
    };
    const tag = document.createElement('script');
    tag.src = 'https://www.youtube.com/iframe_api';
    tag.onerror = () => reject(new Error('Failed to load YouTube IFrame API'));
    document.head.appendChild(tag);
    setTimeout(() => reject(new Error('YouTube IFrame API timed out')), 10000);
  }).catch(err => {
    ytApiPromise = null;
    throw err;
  });
  return ytApiPromise;
}

async function ensurePlayer(): Promise<any> {
  await loadYouTubeApi();
  if (ytPlayer) return ytPlayer;
  ytPlayer = await Promise.race([
    new Promise((resolve) => {
      new window.YT.Player('player-iframe', {
        host: 'https://www.youtube-nocookie.com',
        playerVars: { rel: 0, autoplay: 1 },
        events: {
          onReady: (e: any) => resolve(e.target),
          onStateChange: onPlayerStateChange
        }
      });
    }),
    new Promise((_, reject) =>
      setTimeout(() => reject(new Error('YouTube player init timed out')), 15000)
    )
  ]);
  return ytPlayer;
}

function shuffleVideos(list: Video[]): Video[] {
  const copy = list.slice();
  for (let i = copy.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [copy[i], copy[j]] = [copy[j], copy[i]];
  }
  return copy;
}

function getCurrentPlaybackMode(): WatchEventPayload['playbackMode'] {
  if (!continuousMode) return 'single';
  if (playbackOrder === 'reverse') return 'reverse';
  if (playbackOrder === 'shuffle') return 'shuffle';
  return 'continuous';
}

function getTagDetailsForVideo(v: Video): WatchTagDetail[] {
  const seen = new Set<string>();
  const out: WatchTagDetail[] = [];
  if (v.tags && v.tags.length > 0) {
    v.tags.forEach(raw => {
      const tag = raw.trim();
      if (!tag || seen.has(tag)) return;
      seen.add(tag);
      out.push({
        tag,
        category: tagToCategoryMap.get(tag) || 'その他',
      });
    });
  }
  return out;
}

function generateWatchId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}

function startWatchSession(v: Video): void {
  flushWatchSession(false);
  const mode = getCurrentPlaybackMode();
  const watchId = generateWatchId();
  const tagDetails = getTagDetailsForVideo(v);
  const categories = Array.from(new Set(tagDetails.map(item => item.category)));
  activeWatchSession = {
    watchId,
    video: v,
    startedAt: Date.now(),
    playbackMode: mode,
    repeatOne,
    tagDetails,
  };
  sendWatchEvent({
    action: 'play_start',
    watchId,
    videoId: v.id,
    title: v.title,
    tags: v.tags || [],
    categories,
    tagDetails,
    playbackMode: mode,
    repeatOne,
  });
}

function flushWatchSession(completed: boolean): void {
  if (!activeWatchSession) return;
  const s = activeWatchSession;
  activeWatchSession = null;
  const durationSec = Math.max(0, Math.round((Date.now() - s.startedAt) / 1000));
  const categories = Array.from(new Set(s.tagDetails.map(item => item.category)));
  sendWatchEvent({
    action: 'play_end',
    watchId: s.watchId,
    videoId: s.video.id,
    title: s.video.title,
    tags: s.video.tags || [],
    categories,
    tagDetails: s.tagDetails,
    playbackMode: s.playbackMode,
    repeatOne: s.repeatOne,
    durationSec,
    completed,
  });
}

function onPlayerStateChange(e: any): void {
  if (!currentVideo) return;
  if (e.data === window.YT?.PlayerState?.ENDED || e.data === 0) {
    handleVideoEnded();
  }
}

function updatePlaylistBar(): void {
  if (!playerPlaylistBar || !playerPlaylistTitle || !playerPlaylistPosition) return;
  const showBar = currentVideo !== null;
  playerPlaylistBar.style.display = showBar ? 'flex' : 'none';
  if (!showBar) return;

  const isPlaylist = continuousMode && playlist.length > 1;
  playerPlaylistTitle.textContent = currentVideo ? currentVideo.title : '';
  playerPlaylistPosition.style.display = isPlaylist ? 'inline' : 'none';
  if (isPlaylist) {
    playerPlaylistPosition.textContent = `${playlistIndex + 1} / ${playlist.length}`;
  }

  if (playerPrevBtn) {
    playerPrevBtn.style.display = isPlaylist ? 'flex' : 'none';
    playerPrevBtn.disabled = playlistIndex <= 0;
  }
  if (playerNextBtn) {
    playerNextBtn.style.display = isPlaylist ? 'flex' : 'none';
    playerNextBtn.disabled = playlistIndex >= playlist.length - 1;
  }

  if (playerRepeatBtn) {
    playerRepeatBtn.style.display = 'none';
    playerRepeatBtn.disabled = true;
    playerRepeatBtn.classList.remove('active');
    playerRepeatBtn.setAttribute('aria-pressed', 'false');
  }
  if (playerReverseToggleBtn) {
    playerReverseToggleBtn.style.display = isPlaylist ? 'inline-flex' : 'none';
    const isRev = playbackOrder === 'reverse';
    playerReverseToggleBtn.classList.toggle('active', isRev);
    playerReverseToggleBtn.setAttribute('aria-pressed', String(isRev));
  }
  if (playerShuffleToggleBtn) {
    playerShuffleToggleBtn.style.display = isPlaylist ? 'inline-flex' : 'none';
    const isShuf = playbackOrder === 'shuffle';
    playerShuffleToggleBtn.classList.toggle('active', isShuf);
    playerShuffleToggleBtn.setAttribute('aria-pressed', String(isShuf));
  }
}

function loadVideoIntoPlayer(v: Video): void {
  currentVideo = v;
  updatePlaylistBar();
  startPlaylistWatchdog();
  startWatchSession(v);
  if (ytPlayer) {
    ytPlayer.loadVideoById(v.id);
  } else if (playerIframe) {
    playerIframe.src = `https://www.youtube-nocookie.com/embed/${v.id}?rel=0&autoplay=1&enablejsapi=1&origin=${encodeURIComponent(window.location.origin)}`;
  }
}

function playAt(index: number): void {
  if (index < 0 || index >= playlist.length) return;
  playlistIndex = index;
  loadVideoIntoPlayer(playlist[index]);
}

function replayCurrentVideo(): void {
  if (!currentVideo) return;
  const v = currentVideo;
  flushWatchSession(true);
  startWatchSession(v);
  if (ytPlayer && typeof ytPlayer.seekTo === 'function' && typeof ytPlayer.playVideo === 'function') {
    try {
      ytPlayer.seekTo(0, true);
      ytPlayer.playVideo();
      return;
    } catch {
      // fall through to reload
    }
  }
  if (ytPlayer && typeof ytPlayer.loadVideoById === 'function') {
    ytPlayer.loadVideoById(v.id);
  } else if (playerIframe) {
    playerIframe.src = `https://www.youtube-nocookie.com/embed/${v.id}?rel=0&autoplay=1&enablejsapi=1&origin=${encodeURIComponent(window.location.origin)}`;
  }
}

function playNextInPlaylist(): void {
  if (playlistIndex < playlist.length - 1) {
    playAt(playlistIndex + 1);
  } else {
    closePlayer();
  }
}

function playPrevInPlaylist(): void {
  if (playlistIndex > 0) playAt(playlistIndex - 1);
}

function toggleRepeatOne(): void {
  // 1曲リピートモード封印中
  repeatOne = false;
  if (activeWatchSession) {
    activeWatchSession.repeatOne = false;
  }
  updatePlaylistBar();
}

function toggleReverseOrder(): void {
  if (!continuousMode || basePlaylist.length <= 1) return;
  const curId = currentVideo?.id;
  if (playbackOrder === 'reverse') {
    playbackOrder = 'normal';
    playlist = basePlaylist.slice();
  } else {
    playbackOrder = 'reverse';
    playlist = basePlaylist.slice().reverse();
  }
  const idx = curId ? playlist.findIndex(v => v.id === curId) : 0;
  playlistIndex = idx >= 0 ? idx : 0;
  updatePlaylistBar();
}

function toggleShuffleOrder(): void {
  if (!continuousMode || basePlaylist.length <= 1) return;
  const cur = currentVideo;
  if (playbackOrder === 'shuffle') {
    playbackOrder = 'normal';
    playlist = basePlaylist.slice();
    const idx = cur ? playlist.findIndex(v => v.id === cur.id) : 0;
    playlistIndex = idx >= 0 ? idx : 0;
  } else {
    playbackOrder = 'shuffle';
    if (cur) {
      const rest = shuffleVideos(basePlaylist.filter(v => v.id !== cur.id));
      playlist = [cur, ...rest];
      playlistIndex = 0;
    } else {
      playlist = shuffleVideos(basePlaylist);
      playlistIndex = 0;
    }
  }
  updatePlaylistBar();
}

function startPlaylistWatchdog(): void {
  stopPlaylistWatchdog();
  playlistWatchdog = window.setInterval(() => {
    if (!currentVideo || advancingPlaylist) return;
    if (ytPlayer && typeof ytPlayer.getPlayerState === 'function') {
      try {
        if (ytPlayer.getPlayerState() === 0) handleVideoEnded();
      } catch {
        /* player busy, retry on next tick */
      }
    }
  }, 1000);
}

function stopPlaylistWatchdog(): void {
  if (playlistWatchdog !== null) {
    clearInterval(playlistWatchdog);
    playlistWatchdog = null;
  }
}

function handleVideoEnded(): void {
  if (advancingPlaylist || !currentVideo) return;
  advancingPlaylist = true;
  if (repeatOne) {
    replayCurrentVideo();
  } else if (continuousMode) {
    flushWatchSession(true);
    playNextInPlaylist();
  } else {
    flushWatchSession(true);
  }
  window.setTimeout(() => { advancingPlaylist = false; }, 2000);
}

async function openPlayer(videoId: string, options?: { continuous?: boolean; order?: PlaybackOrder }): Promise<void> {
  if (!playerOverlay) return;

  const filtered = getFilteredVideos();
  if (options?.continuous && filtered.length > 0) {
    basePlaylist = filtered.slice();
    playbackOrder = options.order || 'normal';
    if (playbackOrder === 'reverse') {
      playlist = basePlaylist.slice().reverse();
      playlistIndex = 0;
    } else if (playbackOrder === 'shuffle') {
      playlist = shuffleVideos(basePlaylist);
      playlistIndex = 0;
    } else {
      playlist = basePlaylist.slice();
      const idx = playlist.findIndex(v => v.id === videoId);
      playlistIndex = idx >= 0 ? idx : 0;
    }
    continuousMode = true;
    currentVideo = playlist[playlistIndex];
  } else {
    basePlaylist = [];
    playlist = [];
    playlistIndex = -1;
    continuousMode = false;
    playbackOrder = 'normal';
    currentVideo = videos.find(v => v.id === videoId) || { id: videoId, title: '', tags: [], createdAt: 0 };
  }

  playerOverlay.classList.add('active');
  updatePlaylistBar();

  try {
    await ensurePlayer();
    if (continuousMode) {
      playAt(playlistIndex);
    } else if (currentVideo) {
      loadVideoIntoPlayer(currentVideo);
    }
  } catch (err) {
    console.error('YouTube player init failed, falling back to direct embed:', err);
    if (currentVideo) {
      startPlaylistWatchdog();
      startWatchSession(currentVideo);
    }
    const targetId = currentVideo ? currentVideo.id : videoId;
    if (playerIframe) {
      playerIframe.src = `https://www.youtube-nocookie.com/embed/${targetId}?rel=0&autoplay=1&enablejsapi=1&origin=${encodeURIComponent(window.location.origin)}`;
    }
  }
}

function closePlayer(): void {
  if (!playerOverlay) return;
  flushWatchSession(false);
  playerOverlay.classList.remove('active');
  continuousMode = false;
  playbackOrder = 'normal';
  repeatOne = false;
  stopPlaylistWatchdog();
  basePlaylist = [];
  playlist = [];
  playlistIndex = -1;
  currentVideo = null;
  updatePlaylistBar();
  if (ytPlayer && typeof ytPlayer.stopVideo === 'function') {
    try {
      ytPlayer.stopVideo();
    } catch (err) {
      console.error('Failed to stop player:', err);
    }
  } else if (playerIframe) {
    playerIframe.src = 'about:blank';
  }
}

function updatePlayAllBtn(count: number): void {
  if (!playControls || !playAllBtn) return;
  if (count > 1) {
    playControls.style.display = 'flex';
    const label = playAllBtn.querySelector('span');
    if (label) label.textContent = `連続再生（${count}本）`;
  } else {
    playControls.style.display = 'none';
  }
}

// Modal Logic
function openPinModal(): void {
  if (!pinInput || !pinError || !pinModal) return;
  pinInput.value = '';
  pinError.style.display = 'none';
  pinModal.classList.add('active');
  setTimeout(() => {
    pinInput.focus();
  }, 50);
}

function closeModals(): void {
  if (pinModal) pinModal.classList.remove('active');
  if (settingsModal) settingsModal.classList.remove('active');
  if (editVideoModal) editVideoModal.classList.remove('active');
}

function verifyPin(): void {
  if (!pinInput || !pinModal || !pinError) return;
  const input = pinInput.value;
  if (input === currentPin) {
    pinModal.classList.remove('active');
    openSettings();
  } else {
    pinError.style.display = 'block';
  }
}

// Settings Logic
function openSettings(): void {
  if (!settingsModal) return;
  settingsModal.classList.add('active');
  renderSettingsList();
}

function saveTitle(): void {
  if (!titleInput || !appTitleEl) return;
  const newTitle = titleInput.value.trim();
  if (newTitle) {
    appTitle = newTitle;
    localStorage.setItem('yt_safe_title', appTitle);
    appTitleEl.textContent = appTitle;
    alert('タイトルを保存しました。');
  }
}

function savePin(): void {
  if (!newPinInput) return;
  const newPin = newPinInput.value.trim();
  if (newPin) {
    currentPin = newPin;
    localStorage.setItem('yt_safe_pin', currentPin);
    newPinInput.value = '';
    alert('PINを変更しました。');
  }
}

// Action Handlers using videoService
async function handleAddVideo(): Promise<void> {
  if (!videoUrlInput || !videoTitleInput) return;
  const urlInput = videoUrlInput.value.trim();
  const titleVal = videoTitleInput.value.trim();
  
  if (!urlInput || !titleVal) {
    alert('URLとタイトルを入力してください。');
    return;
  }

  const videoId = extractVideoId(urlInput);
  if (videoId.length !== 11) {
    alert('有効なYouTubeのURLまたはIDではありません。');
    return;
  }

  // Parse tags
  let tags: string[] = [];
  if (videoTagsInput) {
    const tagsVal = videoTagsInput.value.trim();
    if (tagsVal) {
      tags = parseTags(tagsVal);
    }
  }

  try {
    await addVideo(videoId, titleVal, tags);

    videoUrlInput.value = '';
    videoTitleInput.value = '';
    if (videoTagsInput) videoTagsInput.value = '';

    await loadVideos();
  } catch (err) {
    console.error('Failed to add video:', err);
    alert('動画の追加に失敗しました。');
  }
}

async function handleDeleteVideo(id: string): Promise<void> {
  if (confirm('この動画を削除しますか？')) {
    try {
      await deleteVideo(id);
      await loadVideos();
    } catch (err) {
      console.error('Failed to delete video:', err);
      alert('動画の削除に失敗しました。');
    }
  }
}

async function saveVideoData(id: string, newTitle: string, tagsRawString: string): Promise<void> {
  const newTags = parseTags(tagsRawString);

  if (!newTitle.trim()) {
    alert('タイトルを入力してください。');
    return;
  }

  try {
    await updateVideo(id, newTitle.trim(), newTags);
    editingVideoId = null;
    await loadVideos();
  } catch (err) {
    console.error('Failed to update video:', err);
    alert('動画の更新に失敗しました。');
  }
}

function renderSettingsList(): void {
  if (!settingsVideoList) return;
  settingsVideoList.innerHTML = '';
  
  videos.forEach((v) => {
    const item = document.createElement('div');
    item.className = 'video-item';
    
    if (editingVideoId === v.id) {
      // Inline Editing Mode
      const editForm = document.createElement('div');
      editForm.className = 'video-item-edit-form';
      editForm.style.display = 'flex';
      editForm.style.flexDirection = 'column';
      editForm.style.gap = '0.5rem';
      editForm.style.width = '100%';
      
      const titleSpan = document.createElement('div');
      titleSpan.style.fontWeight = '600';
      titleSpan.style.fontSize = '0.9rem';
      titleSpan.textContent = `動画の編集`;
      editForm.appendChild(titleSpan);

      // Title Input Group
      const titleInputGroup = document.createElement('div');
      titleInputGroup.style.display = 'flex';
      titleInputGroup.style.flexDirection = 'column';
      titleInputGroup.style.gap = '0.2rem';
      
      const titleLabel = document.createElement('label');
      titleLabel.textContent = 'タイトル（ファイル名）';
      titleLabel.style.fontSize = '0.75rem';
      titleLabel.style.marginBottom = '0';
      titleInputGroup.appendChild(titleLabel);
      
      const titleInputEl = document.createElement('input');
      titleInputEl.type = 'text';
      titleInputEl.className = 'edit-title-input';
      titleInputEl.style.padding = '0.4rem 0.8rem';
      titleInputEl.style.fontSize = '0.9rem';
      titleInputEl.style.width = '100%';
      titleInputEl.style.boxSizing = 'border-box';
      titleInputEl.value = v.title;
      titleInputGroup.appendChild(titleInputEl);
      editForm.appendChild(titleInputGroup);

      // Tag Input Group
      const tagInputGroup = document.createElement('div');
      tagInputGroup.style.display = 'flex';
      tagInputGroup.style.flexDirection = 'column';
      tagInputGroup.style.gap = '0.2rem';
      
      const tagLabel = document.createElement('label');
      tagLabel.textContent = 'タグ（カンマ区切り）';
      tagLabel.style.fontSize = '0.75rem';
      tagLabel.style.marginBottom = '0';
      tagInputGroup.appendChild(tagLabel);
      
      const tagInputEl = document.createElement('input');
      tagInputEl.type = 'text';
      tagInputEl.className = 'edit-tag-input';
      tagInputEl.style.padding = '0.4rem 0.8rem';
      tagInputEl.style.fontSize = '0.9rem';
      tagInputEl.style.width = '100%';
      tagInputEl.style.boxSizing = 'border-box';
      tagInputEl.value = v.tags ? v.tags.join(', ') : '';
      tagInputGroup.appendChild(tagInputEl);
      editForm.appendChild(tagInputGroup);

      // Buttons Group
      const buttonGroup = document.createElement('div');
      buttonGroup.style.display = 'flex';
      buttonGroup.style.gap = '0.5rem';
      buttonGroup.style.marginTop = '0.2rem';
      
      const saveBtn = document.createElement('button');
      saveBtn.className = 'btn';
      saveBtn.style.padding = '0.4rem 1rem';
      saveBtn.style.fontSize = '0.8rem';
      saveBtn.textContent = '保存';
      saveBtn.addEventListener('click', () => saveVideoData(v.id, titleInputEl.value, tagInputEl.value));
      buttonGroup.appendChild(saveBtn);
      
      const cancelBtn = document.createElement('button');
      cancelBtn.className = 'btn';
      cancelBtn.style.background = 'rgba(255,255,255,0.1)';
      cancelBtn.style.padding = '0.4rem 1rem';
      cancelBtn.style.fontSize = '0.8rem';
      cancelBtn.textContent = 'キャンセル';
      cancelBtn.addEventListener('click', () => {
        editingVideoId = null;
        renderSettingsList();
      });
      buttonGroup.appendChild(cancelBtn);
      
      editForm.appendChild(buttonGroup);
      item.appendChild(editForm);
    } else {
      // Normal Display Mode
      const detailsDiv = document.createElement('div');
      detailsDiv.className = 'video-item-details';
      
      const titleDiv = document.createElement('div');
      titleDiv.className = 'video-item-title';
      titleDiv.textContent = v.title;
      detailsDiv.appendChild(titleDiv);
      
      if (v.tags && v.tags.length > 0) {
        const tagsContainer = document.createElement('div');
        tagsContainer.className = 'video-item-tags';
        v.tags.forEach(tag => {
          const tagSpan = document.createElement('span');
          tagSpan.className = 'video-item-tag';
          tagSpan.textContent = tag;
          tagsContainer.appendChild(tagSpan);
        });
        detailsDiv.appendChild(tagsContainer);
      }
      
      const actionsDiv = document.createElement('div');
      actionsDiv.style.display = 'flex';
      actionsDiv.style.gap = '0.5rem';
      actionsDiv.style.marginRight = '1rem';
      
      const editBtn = document.createElement('button');
      editBtn.className = 'btn';
      editBtn.style.background = 'rgba(255,255,255,0.1)';
      editBtn.style.padding = '0.4rem 0.8rem';
      editBtn.style.fontSize = '0.8rem';
      editBtn.textContent = '編集';
      editBtn.addEventListener('click', () => {
        editingVideoId = v.id;
        renderSettingsList();
      });
      
      const deleteBtn = document.createElement('button');
      deleteBtn.className = 'btn btn-danger';
      deleteBtn.style.padding = '0.4rem 0.8rem';
      deleteBtn.style.fontSize = '0.8rem';
      deleteBtn.textContent = '削除';
      deleteBtn.addEventListener('click', () => handleDeleteVideo(v.id));
      
      actionsDiv.appendChild(editBtn);
      actionsDiv.appendChild(deleteBtn);
      
      item.appendChild(detailsDiv);
      item.appendChild(actionsDiv);
    }
    
    settingsVideoList.appendChild(item);
  });
}

// Edit Video Modal Logic (From Main Grid)
function openEditVideoModal(v: Video): void {
  editingVideoForModal = v;
  if (!editVideoModal || !editVideoTitleInput || !editVideoTagsInput) return;
  
  editVideoTitleInput.value = v.title;
  editVideoTagsInput.value = v.tags ? v.tags.join(', ') : '';
  
  editVideoModal.classList.add('active');
  setTimeout(() => {
    editVideoTitleInput.focus();
  }, 50);
}

async function saveVideoEdit(): Promise<void> {
  if (!editingVideoForModal || !editVideoTitleInput || !editVideoTagsInput || !editVideoModal) return;
  
  const newTitle = editVideoTitleInput.value.trim();
  const tagsVal = editVideoTagsInput.value.trim();
  
  if (!newTitle) {
    alert('タイトルを入力してください。');
    return;
  }
  
  const newTags = parseTags(tagsVal);
    
  try {
    await updateVideo(editingVideoForModal.id, newTitle, newTags);
    
    editVideoModal.classList.remove('active');
    editingVideoForModal = null;
    await loadVideos();
  } catch (err) {
    console.error('Failed to update video:', err);
    alert('動画の更新に失敗しました。');
  }
}

// (escapeHtml moved to utils/html.ts)

// Event Bindings
document.getElementById('open-pin-btn')?.addEventListener('pointerdown', (e) => {
  e.preventDefault();
  openPinModal();
});
document.getElementById('close-player-btn')?.addEventListener('pointerdown', (e) => {
  e.preventDefault();
  closePlayer();
});

// Continuous playback & mode event bindings
playAllBtn?.addEventListener('click', () => {
  const filtered = getFilteredVideos();
  if (filtered.length === 0) return;
  openPlayer(filtered[0].id, { continuous: true, order: 'normal' });
});
playReverseBtn?.addEventListener('click', () => {
  const filtered = getFilteredVideos();
  if (filtered.length === 0) return;
  openPlayer(filtered[filtered.length - 1].id, { continuous: true, order: 'reverse' });
});
playShuffleBtn?.addEventListener('click', () => {
  const filtered = getFilteredVideos();
  if (filtered.length === 0) return;
  openPlayer(filtered[0].id, { continuous: true, order: 'shuffle' });
});
playerNextBtn?.addEventListener('click', playNextInPlaylist);
playerPrevBtn?.addEventListener('click', playPrevInPlaylist);
playerRepeatBtn?.addEventListener('click', toggleRepeatOne);
playerReverseToggleBtn?.addEventListener('click', toggleReverseOrder);
playerShuffleToggleBtn?.addEventListener('click', toggleShuffleOrder);

window.addEventListener('beforeunload', () => {
  flushWatchSession(false);
});

// Watch the raw iframe postMessage stream as well, so the next video starts
// even when the external IFrame widget script fails to load or times out.
// The embed player posts JSON strings; the official widget parses them, so do the same.
window.addEventListener('message', (e: MessageEvent) => {
  if (!e.origin || !e.origin.includes('youtube')) return;
  let d: any = e.data;
  if (typeof d === 'string') {
    try { d = JSON.parse(d); } catch { return; }
  }
  if (!d || typeof d !== 'object') return;
  if (d.event === 'onStateChange' && d.info === 0 && currentVideo) {
    handleVideoEnded();
  }
  // Without the widget JS, state changes also arrive as infoDelivery updates
  if (d.event === 'infoDelivery' && d.info && d.info.playerState === 0 && currentVideo) {
    handleVideoEnded();
  }
});

// Register the direct-embed iframe with the YouTube player via the same
// "listening" handshake the official widget JS performs on every load.
if (playerIframe) {
  playerIframe.addEventListener('load', () => {
    if (!playerIframe.src || playerIframe.src === 'about:blank') return;
    playerIframe.contentWindow?.postMessage(
      JSON.stringify({ event: 'listening', id: 1, channel: 'widget' }), new URL(playerIframe.src).origin
    );
  });
}

document.querySelectorAll('.close-modal-btn').forEach((btn) => {
  btn.addEventListener('pointerdown', (e) => {
    e.preventDefault();
    closeModals();
  });
});

document.getElementById('verify-pin-btn')?.addEventListener('click', verifyPin);

pinInput?.addEventListener('keypress', (e: KeyboardEvent) => {
  if (e.key === 'Enter') {
    verifyPin();
  }
});

document.getElementById('save-title-btn')?.addEventListener('click', saveTitle);
document.getElementById('save-pin-btn')?.addEventListener('click', savePin);
document.getElementById('add-video-btn')?.addEventListener('click', handleAddVideo);

// Edit Video Modal Events
cancelEditBtn?.addEventListener('pointerdown', (e) => {
  e.preventDefault();
  closeModals();
});
saveVideoEditBtn?.addEventListener('click', saveVideoEdit);

// Search Box Event Bindings
if (searchInput) {
  searchInput.addEventListener('input', () => {
    searchKeyword = searchInput.value;
    if (searchClearBtn) {
      searchClearBtn.style.display = searchKeyword ? 'flex' : 'none';
    }
    renderGrid();
  });
}

if (searchClearBtn) {
  searchClearBtn.addEventListener('click', () => {
    if (searchInput) {
      searchInput.value = '';
      searchKeyword = '';
      searchClearBtn.style.display = 'none';
      renderGrid();
      searchInput.focus();
    }
  });
}

if (tagClearBtn) {
  tagClearBtn.addEventListener('click', () => {
    activeTagFilters = [];
    updateTagActiveStates();
    renderCategoryFilters();
    renderGrid();
  });
}

// Header Sync Button Event Binding
headerSyncBtn?.addEventListener('click', async () => {
  try {
    const res = await triggerSync();
    if (res) {
      let msg = `同期に成功しました！\n動画 - 追加: ${res.added}件, 更新: ${res.updated}件, 削除: ${res.deleted}件, 送信: ${res.pushed}件`;
      alert(msg);
    }
  } catch (err: any) {
    alert(`同期に失敗しました。\nエラー: ${err.message}`);
  }
});
