// useConversations keeps every conversation in localStorage under
// "sentinel_conversations" — there is no server-side conversation store in
// Sentinel (POST /v1/ask is stateless per-request), so history only exists
// client-side, exactly as the spec's "your choice" allowance for v1.
window.Sentinel = window.Sentinel || {};

const STORAGE_KEY = "sentinel_conversations";
const MAX_CONVERSATIONS = 50;

function uuid() {
  if (window.crypto && window.crypto.randomUUID) return window.crypto.randomUUID();
  return "xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx".replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0;
    const v = c === "x" ? r : (r & 0x3) | 0x8;
    return v.toString(16);
  });
}

function loadAll() {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    return raw ? JSON.parse(raw) : [];
  } catch (err) {
    return [];
  }
}

function saveAll(conversations) {
  const trimmed = conversations
    .slice()
    .sort((a, b) => new Date(b.updatedAt) - new Date(a.updatedAt))
    .slice(0, MAX_CONVERSATIONS);
  localStorage.setItem(STORAGE_KEY, JSON.stringify(trimmed));
  return trimmed;
}

function reducer(state, action) {
  switch (action.type) {
    case "CREATE": {
      const now = new Date().toISOString();
      const conversation = {
        id: action.id,
        title: "New chat",
        createdAt: now,
        updatedAt: now,
        provider: action.provider || "",
        messages: [],
      };
      return saveAll([conversation, ...state]);
    }
    case "DELETE":
      return saveAll(state.filter((c) => c.id !== action.id));
    case "RENAME":
      return saveAll(state.map((c) => (c.id === action.id ? { ...c, title: action.title } : c)));
    case "SET_PROVIDER":
      return saveAll(state.map((c) => (c.id === action.id ? { ...c, provider: action.provider } : c)));
    case "APPEND_MESSAGE": {
      return saveAll(
        state.map((c) => {
          if (c.id !== action.id) return c;
          const messages = [...c.messages, action.message];
          const title = c.messages.length === 0 && action.message.role === "user" ? action.message.content.slice(0, 50) : c.title;
          return { ...c, messages, title, updatedAt: new Date().toISOString() };
        })
      );
    }
    case "REPLACE_MESSAGE": {
      return saveAll(
        state.map((c) => {
          if (c.id !== action.id) return c;
          return {
            ...c,
            messages: c.messages.map((m) => (m.id === action.messageId ? { ...m, ...action.patch } : m)),
            updatedAt: new Date().toISOString(),
          };
        })
      );
    }
    default:
      return state;
  }
}

window.Sentinel.useConversations = function useConversations() {
  const [conversations, dispatch] = React.useReducer(reducer, undefined, loadAll);
  const [activeId, setActiveId] = React.useState(null);

  const newConversation = React.useCallback((provider) => {
    const id = uuid();
    dispatch({ type: "CREATE", id, provider });
    return id;
  }, []);

  const deleteConversation = React.useCallback(
    (id) => {
      dispatch({ type: "DELETE", id });
      setActiveId((current) => (current === id ? null : current));
    },
    []
  );

  const renameConversation = React.useCallback((id, title) => dispatch({ type: "RENAME", id, title }), []);
  const setConversationProvider = React.useCallback((id, provider) => dispatch({ type: "SET_PROVIDER", id, provider }), []);
  const appendMessage = React.useCallback((id, message) => dispatch({ type: "APPEND_MESSAGE", id, message }), []);
  const replaceMessage = React.useCallback((id, messageId, patch) => dispatch({ type: "REPLACE_MESSAGE", id, messageId, patch }), []);

  const activeConversation = conversations.find((c) => c.id === activeId) || null;

  const grouped = React.useMemo(() => {
    const groups = { Today: [], Yesterday: [], "Previous 7 days": [], Older: [] };
    for (const c of conversations) {
      const label = window.Sentinel.time.groupLabel(c.updatedAt);
      groups[label].push(c);
    }
    return groups;
  }, [conversations]);

  return {
    conversations,
    grouped,
    activeId,
    setActiveId,
    activeConversation,
    newConversation,
    deleteConversation,
    renameConversation,
    setConversationProvider,
    appendMessage,
    replaceMessage,
  };
};
