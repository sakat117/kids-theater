/**
 * Extract a YouTube 11-character video ID from a URL or raw ID string.
 * Supports watch URLs, short links (youtu.be), embed URLs, and bare IDs.
 */
export function extractVideoId(input: string): string {
  const regExp = /^.*(youtu.be\/|v\/|u\/\w\/|embed\/|watch\?v=|\&v=)([^#\&\?]*).*/;
  const match = input.match(regExp);
  return (match && match[2].length === 11) ? match[2] : input;
}

/**
 * Build a youtube-nocookie.com embed URL for the given video ID.
 */
export function buildEmbedUrl(videoId: string): string {
  return `https://www.youtube-nocookie.com/embed/${videoId}?rel=0&autoplay=1&modestbranding=1`;
}
