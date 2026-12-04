import { cubicOut } from 'svelte/easing';
import { fade } from 'svelte/transition';

export function dialogFade(node: Element) {
  const duration = parseFloat(getComputedStyle(node).getPropertyValue('--motion-dialog')) || 0;
  return fade(node, { duration, easing: cubicOut });
}
