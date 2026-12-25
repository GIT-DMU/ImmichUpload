let queue = Promise.resolve();

/** Draws small previews one after the other, so that phones do not run out of memory. */
export function drawThumbnail(file: File, canvas: () => HTMLCanvasElement | null): Promise<boolean> {
  const drawn = queue.then(async () => {
    if (!canvas()) return false;
    try {
      const image = await createImageBitmap(file, { resizeWidth: 320, resizeQuality: 'medium' });
      const target = canvas();
      if (target) {
        target.width = image.width;
        target.height = image.height;
        target.getContext('2d')?.drawImage(image, 0, 0);
      }
      image.close();
      return true;
    } catch {
      return false; // The browser cannot decode this format, for example HEIC in Chrome.
    }
  });
  queue = drawn.then(() => undefined);
  return drawn;
}
