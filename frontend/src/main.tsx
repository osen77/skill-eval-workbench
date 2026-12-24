import React from 'react';
import { createRoot } from 'react-dom/client';
import { SkillEvalApp } from './App';
import './styles.css';

export function syncThemeColor(theme: string) {
  const dark = theme === 'dark';
  const meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]');
  if (meta) meta.content = dark ? '#1e2127' : '#f5f6f8';
  const statusBar = document.querySelector<HTMLMetaElement>('meta[name="apple-mobile-web-app-status-bar-style"]');
  if (statusBar) statusBar.content = dark ? 'black-translucent' : 'default';
}

const initialTheme = localStorage.getItem('skill-eval-theme') || 'dark';
document.documentElement.dataset.theme = initialTheme;
syncThemeColor(initialTheme);
const basePath = (document.documentElement.dataset.basepath || '').replace(/\/+$/, '');
createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <SkillEvalApp apiBase={`${basePath}/api`} basename={basePath || '/'} />
  </React.StrictMode>,
);
