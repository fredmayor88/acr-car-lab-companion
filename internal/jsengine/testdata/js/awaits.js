// Test module with a top-level await, as the site's js/i18n.js has.
import { twice } from './lib/util.js';

export const ready = await Promise.resolve().then(() => twice(21));
