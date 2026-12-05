import { mount } from 'svelte';
import App from './App.svelte';
import './design/tokens.css';
import './design/themes.css';
import './design/typography.css';
import './app.css';
import './design/layout.css';

mount(App, { target: document.getElementById('app')! });
