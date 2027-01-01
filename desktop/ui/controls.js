'use strict';

// A select-only combobox. Focus stays on the trigger while the list is open.
class Dropdown {
  static open = null;

  constructor(button, items = []) {
    this.button = button;
    button.classList.add('dropdown');
    button.setAttribute('role', 'combobox');
    button.setAttribute('aria-haspopup', 'listbox');
    button.setAttribute('aria-expanded', 'false');
    button.onclick = () => this.menu ? this.close() : this.show();
    button.onkeydown = (event) => this.key(event);
    button.onblur = () => this.close();
    this.setItems(items);
  }

  setItems(items, value = this.button.value) {
    this.close();
    this.items = items;
    const current = items.find(item => item.value === value && !item.disabled);
    this.select(current || items.find(item => !item.disabled));
  }

  render(element, item) {
    element.replaceChildren();
    if (item?.icon) element.append(item.icon());
    const text = document.createElement('span');
    text.className = 'choice-text';
    text.textContent = item?.label ?? '—';
    element.append(text);
  }

  select(item, notify = false) {
    if (item?.disabled) return;
    this.close();
    const previous = this.button.value;
    this.button.value = item?.value ?? '';
    this.render(this.button, item);
    if (notify && previous !== this.button.value)
      this.button.dispatchEvent(new Event('change', { bubbles: true }));
  }

  show() {
    if (this.button.disabled || !this.items.some(item => !item.disabled)) return;
    Dropdown.open?.close();
    this.button.focus({ preventScroll: true });
    Dropdown.open = this;
    const menu = this.menu = document.createElement('div');
    menu.className = 'choice-menu';
    menu.id = this.button.id + '-options';
    menu.setAttribute('role', 'listbox');
    menu.setAttribute('aria-label', this.button.getAttribute('aria-label'));
    this.button.setAttribute('aria-controls', menu.id);
    this.button.setAttribute('aria-expanded', 'true');
    this.items.forEach((item, i) => {
      const row = document.createElement('div');
      row.dataset.value = item.value;
      row.id = menu.id + '-' + i;
      row.setAttribute('role', 'option');
      row.setAttribute('aria-selected', String(this.button.value === item.value));
      if (item.disabled) row.setAttribute('aria-disabled', 'true');
      this.render(row, item);
      row.onpointermove = e => {
        if (e.pointerType === 'mouse' && !item.disabled) this.highlight(i, false);
      };
      row.onclick = () => this.select(item, true);
      menu.append(row);
    });
    // Escape clipping and stacking contexts, including a modal dialog's scroll area.
    if (menu.showPopover) menu.setAttribute('popover', 'manual');
    (this.button.closest('dialog[open]') || document.body).append(menu);
    menu.showPopover?.();
    menu.onmousedown = e => e.preventDefault();
    this.listeners = new AbortController();
    const signal = this.listeners.signal;
    const place = e => { if (e.target !== menu) this.place(); };
    window.addEventListener('resize', place, { signal });
    window.addEventListener('scroll', place, { capture: true, signal });
    window.addEventListener('blur', () => this.close(), { signal });
    document.addEventListener('pointerdown', e => {
      if (!menu.contains(e.target) && !this.button.contains(e.target)) this.close();
    }, { capture: true, signal });
    this.observer = new ResizeObserver(() => this.place());
    this.observer.observe(this.button);
    this.observer.observe(menu);
    this.place();
    this.highlight(this.items.findIndex(item => item.value === this.button.value));
  }

  place() {
    const menu = this.menu;
    if (!menu) return;
    const rect = this.button.getBoundingClientRect();
    const edge = 10, gap = 6;
    const width = document.documentElement.clientWidth;
    const height = document.documentElement.clientHeight;
    const scroller = this.button.closest('.scroll, dialog');
    const clip = scroller?.getBoundingClientRect();
    if (!rect.width || rect.bottom <= (clip?.top ?? 0) || rect.top >= (clip?.bottom ?? height))
      return this.close();
    menu.style.minWidth = Math.min(rect.width, width - 2 * edge) + 'px';
    const below = height - rect.bottom - edge - gap;
    const above = rect.top - gap - edge;
    const up = below < Math.min(menu.scrollHeight + 2, 320) && above > below;
    menu.style.maxHeight = Math.min(320, Math.max(0, up ? above : below)) + 'px';
    menu.style.left = Math.max(edge, Math.min(rect.left, width - menu.offsetWidth - edge)) + 'px';
    menu.style.top = (up ? rect.top - gap - menu.offsetHeight : rect.bottom + gap) + 'px';
    this.button.classList.toggle('opens-up', up);
  }

  highlight(i, reveal = true) {
    if (!this.menu || i < 0) return;
    const row = this.menu.children[i];
    this.menu.children[this.active]?.classList.remove('highlight');
    this.active = i;
    row.classList.add('highlight');
    this.button.setAttribute('aria-activedescendant', row.id);
    if (reveal) {
      const top = row.offsetTop;
      const bottom = top + row.offsetHeight;
      if (top < this.menu.scrollTop) this.menu.scrollTop = top;
      else if (bottom > this.menu.scrollTop + this.menu.clientHeight)
        this.menu.scrollTop = bottom - this.menu.clientHeight;
    }
  }

  close() {
    if (!this.menu) return;
    this.listeners.abort();
    this.observer.disconnect();
    this.menu.remove();
    this.menu = Dropdown.open = null;
    this.button.classList.remove('opens-up');
    this.button.setAttribute('aria-expanded', 'false');
    this.button.removeAttribute('aria-controls');
    this.button.removeAttribute('aria-activedescendant');
    this.prefix = '';
    this.typed = undefined;
  }

  key(event) {
    const key = event.key;
    if (key === 'Tab') return this.close();
    if (event.ctrlKey || event.metaKey || event.isComposing) return;
    const text = key.length === 1 && key !== ' ' && !event.altKey;
    if (!text && !['ArrowDown', 'ArrowUp', 'Home', 'End', 'Enter', ' ', 'Escape'].includes(key)) return;
    if (!this.menu && key === 'Escape') return;
    event.preventDefault();
    event.stopPropagation();
    if (key === 'Escape') return this.close();
    if (key === 'Enter' || key === ' ') {
      if (!event.repeat) this.menu ? this.select(this.items[this.active], true) : this.show();
      return;
    }
    if (!this.menu) this.show();
    if (!this.menu) return;
    if (text) {
      const now = performance.now();
      this.prefix = (now - this.typed < 700 ? this.prefix : '') + key.toLowerCase();
      this.typed = now;
      return this.highlight(this.items.findIndex(item =>
        !item.disabled && item.label.toLowerCase().startsWith(this.prefix)));
    }
    const step = key === 'ArrowUp' || key === 'End' ? -1 : 1;
    let i = key === 'Home' ? 0 : key === 'End' ? this.items.length - 1 : this.active + step;
    while (this.items[i]?.disabled) i += step;
    if (this.items[i]) this.highlight(i);
  }
}

const dropdowns = {};
for (const button of document.querySelectorAll('button[data-dropdown]'))
  dropdowns[button.id] = new Dropdown(button, Array.from(button.querySelectorAll('span'), span => ({
    value: span.dataset.value, label: span.textContent,
  })));
