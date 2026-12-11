import DefaultTheme from 'vitepress/theme';
import { h } from 'vue';
import AgentDocBar from './AgentDocBar.vue';
import './custom.css';

export default {
  extends: DefaultTheme,
  Layout() {
    return h(DefaultTheme.Layout, null, {
      'doc-before': () => h(AgentDocBar),
    });
  },
};
