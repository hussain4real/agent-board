<script setup lang="ts">
import { computed, ref } from 'vue';
import { useData, withBase } from 'vitepress';

const { page, frontmatter } = useData();
const copied = ref<'md' | 'prompt' | null>(null);

const isDocPage = computed(() => frontmatter.value.layout !== 'home' && page.value.relativePath.endsWith('.md'));

const rawMarkdownPath = computed(() => withBase(`/${page.value.relativePath}`));
const llmsPath = computed(() => withBase('/llms.txt'));

async function copyMarkdown() {
  try {
    const res = await fetch(rawMarkdownPath.value);
    if (!res.ok) return;
    const text = await res.text();
    await navigator.clipboard.writeText(text);
    copied.value = 'md';
    setTimeout(() => {
      if (copied.value === 'md') copied.value = null;
    }, 2000);
  } catch {
    window.open(rawMarkdownPath.value, '_blank');
  }
}

async function copyAgentPrompt() {
  const origin = typeof window !== 'undefined' ? window.location.origin : 'https://hussain4real.github.io';
  const rawUrl = `${origin}${rawMarkdownPath.value}`;
  const llmsUrl = `${origin}${llmsPath.value}`;
  const prompt = `Read ${rawUrl} (and ${llmsUrl} if you need other Agent Board guides) and follow its instructions step by step.`;
  try {
    await navigator.clipboard.writeText(prompt);
    copied.value = 'prompt';
    setTimeout(() => {
      if (copied.value === 'prompt') copied.value = null;
    }, 2000);
  } catch {
    window.open(rawMarkdownPath.value, '_blank');
  }
}
</script>

<template>
  <div v-if="isDocPage" class="agent-doc-bar">
    <span class="agent-doc-bar__label">Agent-friendly doc — raw Markdown available</span>
    <div class="agent-doc-bar__actions">
      <button type="button" class="agent-doc-bar__btn agent-doc-bar__btn--primary" @click="copyAgentPrompt">
        {{ copied === 'prompt' ? 'Copied agent prompt' : 'Copy prompt for agent' }}
      </button>
      <button type="button" class="agent-doc-bar__btn" @click="copyMarkdown">
        {{ copied === 'md' ? 'Copied Markdown' : 'Copy as Markdown' }}
      </button>
      <a :href="rawMarkdownPath" target="_blank" rel="noopener" class="agent-doc-bar__btn">
        Raw .md
      </a>
      <a :href="llmsPath" target="_blank" rel="noopener" class="agent-doc-bar__btn">
        llms.txt
      </a>
    </div>
  </div>
</template>
