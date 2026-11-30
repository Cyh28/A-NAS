// A photo waiting to upload shows as a small copy drawn from the file. The
// copies are drawn one at a time: a phone that decoded every chosen photo at
// full size at once, some 48 MB each for 12 megapixels, would stall the page
// for as long as it took and could run out of memory.
export interface Preview {
  // url is a small JPEG; none where the browser could not draw the photo
  // (HEIC outside Safari), whose shape is then unknown too.
  url?: string;
  aspect?: number;
}

const longSide = 320;
let queue: Promise<unknown> = Promise.resolve();

// previewOf draws the photo after the ones asked for before it. wanted is
// asked just before drawing, so photos dropped from the queue meanwhile
// cost nothing.
export function previewOf(file: File, wanted: () => boolean = () => true): Promise<Preview> {
  const drawn = queue.then(() => (wanted() ? draw(file) : {}));
  queue = drawn.catch(() => undefined);
  return drawn;
}

async function draw(file: File): Promise<Preview> {
  let source: string | undefined;
  try {
    source = URL.createObjectURL(file);
    const image = new Image();
    image.src = source;
    await image.decode();
    const { naturalWidth: width, naturalHeight: height } = image;
    if (!width || !height) return {};
    const scale = Math.min(1, longSide / Math.max(width, height));
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(width * scale));
    canvas.height = Math.max(1, Math.round(height * scale));
    canvas.getContext("2d")?.drawImage(image, 0, 0, canvas.width, canvas.height);
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/jpeg", 0.8));
    // iOS keeps a canvas's memory until it is shrunk.
    canvas.width = canvas.height = 0;
    image.removeAttribute("src");
    return { url: blob ? URL.createObjectURL(blob) : undefined, aspect: width / height };
  } catch {
    return {};
  } finally {
    if (source) URL.revokeObjectURL(source);
  }
}
