import { ref, watch } from 'vue';
import { useUserStore } from '@/stores/user'; // Assuming you have a Pinia store for user
import { strObjInterpolation } from '@/utils/text.js';
import { es, ca, enUS } from 'date-fns/locale'

const mapLangFns = { 
  es_ES: es,
  en_US: enUS
}

/**
 * Navigates inside `obj` with `path` string, example 'path.to.variable'
 *
 * Usage:
 * navigate({a: {b: true}}, "a.b") // returns true
 *
 * Returns null if variable is not found
 */

const objNavigate = (obj, path) => {
  path = path.split('.');
  try {
    return path.reduce((a, v) => a[v], obj);
  } catch {
    return null;
  }
};

const getInitialLanguage = () => {
  if (typeof navigator === 'undefined') {
    return 'es_ES';
  }
  const browserLang = navigator.language;
  const supportedLangs = ['es_ES', 'en_US'];

  // Format 'en-US' to 'en_US' and check for a direct match
  const formattedLang = browserLang.replace('-', '_');
  if (supportedLangs.includes(formattedLang)) {
    return formattedLang;
  }

  // Check for a partial match (e.g., 'es' from 'es-MX')
  const langPrefix = browserLang.split('-')[0];
  const partialMatch = Object.keys(mapLangFns).find(lang => lang.startsWith(langPrefix));
  if (partialMatch) {
    return partialMatch;
  }

  // Fallback to Spanish if no match is found
  return 'es_ES';
};

export const initialLanguage = getInitialLanguage();

export function useI18n(i18nLocales) {
  const userStore = useUserStore();
  const i18nLang = ref(initialLanguage);
  const dateLocale = ref(mapLangFns[i18nLang.value]);


  // Method to get translated string with optional interpolations
  const i18n = (str, interpolations) => {
    const lang = i18nLang.value || 'es_ES';
    const locales = i18nLocales[lang] || i18nLocales['es_ES'] || {};
    str = objNavigate(locales, str) || `{{ ${str} }}`;
    return strObjInterpolation(str, interpolations);
  };

  // Method to set the language
  const i18nSetLang = (lang) => {
    if (lang && mapLangFns[lang]) {
      i18nLang.value = lang;
      dateLocale.value = mapLangFns[lang];
    } else {
      // Fallback to a default language if the provided one is invalid
      i18nLang.value = initialLanguage;
      dateLocale.value = mapLangFns[initialLanguage];
    }
  };

  // Watch for userLanguagePreference changes
  watch(() => userStore.userLanguagePreference, (newVal) => {
    if (newVal) {
      i18nSetLang(newVal);
    }
  }, { immediate: true });

  // Set initial language on mount if not set by watcher
  if (!userStore.userLanguagePreference) {
    i18nSetLang(initialLanguage);
  }

  return {
    i18n,
    i18nSetLang,
    i18nLang,
    dateLocale,
    initialLanguage
  };
}
