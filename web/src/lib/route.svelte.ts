/**
 * The part of the hash after the tab: "edit/home" for #/display/edit/home.
 * App keeps it up to date; a screen with views of its own reads it.
 */
export const route = $state({ sub: '' });

/** Opens a view of the current screen, such as go('display', 'edit/home'). */
export function go(tab: string, sub = '') {
  location.hash = '#/' + tab + (sub ? '/' + sub : '');
}
