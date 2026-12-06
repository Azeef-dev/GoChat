(() => {
    "use strict";

    const $ = (id) => document.getElementById(id);

    const ROOM_ICONS = {
        general: "message-circle",
        tech: "code",
        gaming: "gamepad-2",
        random: "dices",
    };

    const DEFAULT_ICON = "hash";
    const USERNAME_REGEX = /^[A-Za-z0-9_]{2,20}$/;

    const els = {
        loginView: $("login-view"),
        chatView: $("chat-view"),
        loginForm: $("login-form"),
        usernameInput: $("username"),
        roomGrid: $("room-grid"),
        loginError: $("login-error"),
        roomList: $("room-list"),
        userList: $("user-list"),
        roomTitle: $("room-title"),
        roomIcon: $("room-icon"),
        onlineCount: $("online-count"),
        messages: $("messages"),
        typing: $("typing"),
        messageForm: $("message-form"),
        messageInput: $("message-input"),
        meName: $("me-name"),
        meAvatar: $("me-avatar"),
        leaveBtn: $("leave-btn"),
        menuBtn: $("menu-btn"),
        sidebar: $("sidebar"),
        overlay: $("overlay"),
        status: $("conn-status"),
    };

    const state = {
        username: "",
        room: "general",
        selectedRoom: "general",
        rooms: [],
        ws: null,
        retries: 0,
        reconnectTimer: null,
        typingUsers: new Map(),
        lastTypingSent: 0,
    };

    /* ================= THEME HANDLING ================= */
    function initTheme() {
        const savedTheme = localStorage.getItem("gochat:theme");
        const prefersLight = window.matchMedia("(prefers-color-scheme: light)").matches;
        const theme = savedTheme || (prefersLight ? "light" : "dark");
        applyTheme(theme);

        document.querySelectorAll(".theme-toggle").forEach((btn) => {
            btn.addEventListener("click", () => {
                const current = document.documentElement.getAttribute("data-theme");
                const next = current === "dark" ? "light" : "dark";
                applyTheme(next);
                localStorage.setItem("gochat:theme", next);
            });
        });
    }

    function applyTheme(theme) {
        document.documentElement.setAttribute("data-theme", theme);
    }

    /* ================= DOM HELPERS ================= */
    function el(tag, className, text) {
        const node = document.createElement(tag);
        if (className) node.className = className;
        if (text !== undefined) node.textContent = text;
        return node;
    }

    function icon(name) {
        const i = document.createElement("i");
        i.setAttribute("data-lucide", name);
        return i;
    }

    function iconFor(roomName) {
        return ROOM_ICONS[roomName] || DEFAULT_ICON;
    }

    function refreshIcons() {
        if (window.lucide) window.lucide.createIcons();
    }

    function colorFor(name) {
        let hash = 0;
        for (let i = 0; i < name.length; i++) {
            hash = name.charCodeAt(i) + ((hash << 5) - hash);
        }
        return `hsl(${Math.abs(hash) % 360}, 65%, 52%)`;
    }

    function makeAvatar(name) {
        const avatar = el("div", "avatar", name.charAt(0).toUpperCase());
        avatar.style.background = colorFor(name);
        return avatar;
    }

    function formatTime(iso) {
        return new Date(iso).toLocaleTimeString([], {
            hour: "2-digit",
            minute: "2-digit",
        });
    }

    function pushNode(node, force = false) {
        const box = els.messages;
        const nearBottom =
            box.scrollHeight - box.scrollTop - box.clientHeight < 120;

        box.appendChild(node);

        if (force || nearBottom) {
            box.scrollTop = box.scrollHeight;
        }
    }

    /* ================= ROOMS & NAVIGATION ================= */
    async function loadRooms() {
        try {
            const res = await fetch("/api/rooms");
            state.rooms = await res.json();
            renderRooms();
        } catch (err) {
            console.error("Could not load rooms", err);
        }
    }

    function renderRooms() {
        els.roomGrid.replaceChildren();

        state.rooms.forEach((room) => {
            const card = el("button", "room-card");
            card.type = "button";
            if (room.name === state.selectedRoom) card.classList.add("active");

            const iconBox = el("span", "room-icon");
            iconBox.appendChild(icon(iconFor(room.name)));

            const info = el("div");
            info.append(
                el("span", "room-name", room.name),
                el("span", "room-users", `${room.users} online`)
            );

            card.append(iconBox, info);

            card.addEventListener("click", () => {
                state.selectedRoom = room.name;
                renderRooms();
            });

            els.roomGrid.appendChild(card);
        });

        els.roomList.replaceChildren();

        state.rooms.forEach((room) => {
            const item = el("button", "room-item");
            item.type = "button";
            if (room.name === state.room) item.classList.add("active");

            const iconBox = el("span", "room-icon");
            iconBox.appendChild(icon(iconFor(room.name)));

            item.append(
                iconBox,
                el("span", "room-name", room.name),
                el("span", "badge", String(room.users))
            );

            item.addEventListener("click", () => switchRoom(room.name));
            els.roomList.appendChild(item);
        });

        refreshIcons();
    }

    async function switchRoom(name) {
        closeSidebar();
        if (name === state.room) return;

        const error = await enterRoom(name);
        if (error) addSystem(error);
    }

    async function checkJoin(username, room) {
        const params = new URLSearchParams({ username, room });
        const res = await fetch("/api/check?" + params);
        if (res.ok) return null;

        const data = await res.json().catch(() => ({}));
        return data.error || "Unable to join this room.";
    }

    async function enterRoom(room) {
        const error = await checkJoin(state.username, room);
        if (error) return error;

        closeSocket();
        clearChat();
        state.room = room;
        updateHeader();
        renderRooms();
        connect();
        return null;
    }

    function updateHeader() {
        els.roomTitle.textContent = state.room;
        els.roomIcon.replaceChildren(icon(iconFor(state.room)));

        els.meName.textContent = state.username;
        els.meAvatar.textContent = state.username.charAt(0).toUpperCase();
        els.meAvatar.style.background = colorFor(state.username);

        refreshIcons();
    }

    /* ================= WEBSOCKET & MESSAGING ================= */
    function connect() {
        const protocol = location.protocol === "https:" ? "wss" : "ws";
        const params = new URLSearchParams({
            username: state.username,
            room: state.room,
        });

        const ws = new WebSocket(`${protocol}://${location.host}/ws?${params}`);
        state.ws = ws;
        setStatus("connecting");

        ws.onopen = () => {
            state.retries = 0;
            setStatus("online");
            els.messageInput.focus();
        };

        ws.onmessage = (event) => {
            try {
                handleMessage(JSON.parse(event.data));
            } catch (err) {
                console.error("Bad message", err);
            }
        };

        ws.onclose = () => {
            if (state.ws !== ws) return;
            setStatus("offline");
            scheduleReconnect();
        };
    }

    function closeSocket() {
        clearTimeout(state.reconnectTimer);

        if (state.ws) {
            const old = state.ws;
            state.ws = null;
            old.close();
        }
    }

    function scheduleReconnect() {
        if (state.retries === 0) {
            addSystem("Connection lost. Trying to reconnect...");
        }

        const delay = Math.min(1000 * 2 ** state.retries, 10000);
        state.retries++;
        state.reconnectTimer = setTimeout(connect, delay);
    }

    function setStatus(status) {
        const labels = {
            online: "Online",
            offline: "Offline",
            connecting: "Connecting",
        };

        els.status.className = `status ${status}`;
        els.status.textContent = labels[status];
    }

    function handleMessage(msg) {
        switch (msg.type) {
            case "history":
                els.messages.replaceChildren();
                (msg.history || []).forEach(addChat);
                els.messages.scrollTop = els.messages.scrollHeight;
                break;
            case "chat":
                removeTyping(msg.username);
                addChat(msg);
                break;
            case "system":
                addSystem(msg.content);
                break;
            case "users":
                renderUsers(msg.users || []);
                loadRooms();
                break;
            case "typing":
                showTyping(msg.username);
                break;
        }
    }

    function addChat(msg) {
        const mine = msg.username === state.username;
        const row = el("div", "msg" + (mine ? " mine" : ""));

        if (!mine) row.appendChild(makeAvatar(msg.username));

        const body = el("div", "msg-body");
        const meta = el("div", "msg-meta");

        if (!mine) meta.appendChild(el("span", "msg-name", msg.username));
        meta.appendChild(el("span", "msg-time", formatTime(msg.timestamp)));

        body.append(meta, el("div", "bubble", msg.content));
        row.appendChild(body);

        pushNode(row, mine);
    }

    function addSystem(text) {
        pushNode(el("div", "system", text));
    }

    function clearChat() {
        els.messages.replaceChildren();
        els.userList.replaceChildren();
        els.onlineCount.textContent = "0 online";

        state.typingUsers.forEach((timer) => clearTimeout(timer));
        state.typingUsers.clear();
        renderTyping();
    }

    function renderUsers(users) {
        els.onlineCount.textContent = `${users.length} online`;
        els.userList.replaceChildren();

        users.forEach((name) => {
            const li = el("li", "user-item");
            li.appendChild(makeAvatar(name));
            li.appendChild(el("span", "", name));

            if (name === state.username) {
                li.appendChild(el("span", "you-tag", "(you)"));
            }

            li.appendChild(el("span", "dot"));
            els.userList.appendChild(li);
        });
    }

    function showTyping(name) {
        if (name === state.username) return;

        clearTimeout(state.typingUsers.get(name));
        const timer = setTimeout(() => removeTyping(name), 3000);
        state.typingUsers.set(name, timer);
        renderTyping();
    }

    function removeTyping(name) {
        clearTimeout(state.typingUsers.get(name));
        state.typingUsers.delete(name);
        renderTyping();
    }

    function renderTyping() {
        const names = [...state.typingUsers.keys()];

        if (names.length === 0) {
            els.typing.textContent = "";
        } else if (names.length === 1) {
            els.typing.textContent = `${names[0]} is typing...`;
        } else if (names.length === 2) {
            els.typing.textContent = `${names[0]} and ${names[1]} are typing...`;
        } else {
            els.typing.textContent = "Several people are typing...";
        }
    }

    function send(payload) {
        if (state.ws && state.ws.readyState === WebSocket.OPEN) {
            state.ws.send(JSON.stringify(payload));
            return true;
        }
        return false;
    }

    /* ================= EVENT LISTENERS ================= */
    els.messageForm.addEventListener("submit", (e) => {
        e.preventDefault();

        const content = els.messageInput.value.trim();
        if (!content) return;

        if (send({ type: "chat", content })) {
            els.messageInput.value = "";
        }
    });

    els.messageInput.addEventListener("input", () => {
        const now = Date.now();

        if (now - state.lastTypingSent > 2000) {
            state.lastTypingSent = now;
            send({ type: "typing" });
        }
    });

    function showLoginError(text) {
        els.loginError.textContent = text;
        els.loginError.classList.remove("hidden");
    }

    els.loginForm.addEventListener("submit", async (e) => {
        e.preventDefault();
        els.loginError.classList.add("hidden");

        const username = els.usernameInput.value.trim();

        if (!USERNAME_REGEX.test(username)) {
            showLoginError(
                "Username must be 2-20 characters (letters, numbers, underscore)."
            );
            return;
        }

        state.username = username;

        let error;
        try {
            error = await enterRoom(state.selectedRoom);
        } catch (err) {
            error = "Could not reach the server. Please try again.";
        }

        if (error) {
            showLoginError(error);
            return;
        }

        localStorage.setItem("gochat:username", username);
        els.loginView.classList.add("hidden");
        els.chatView.classList.remove("hidden");
    });

    els.leaveBtn.addEventListener("click", () => {
        closeSocket();
        clearChat();
        closeSidebar();

        els.chatView.classList.add("hidden");
        els.loginView.classList.remove("hidden");
        loadRooms();
    });

    function openSidebar() {
        els.sidebar.classList.add("open");
        els.overlay.classList.add("show");
    }

    function closeSidebar() {
        els.sidebar.classList.remove("open");
        els.overlay.classList.remove("show");
    }

    els.menuBtn.addEventListener("click", openSidebar);
    els.overlay.addEventListener("click", closeSidebar);

    /* ================= INIT ================= */
    initTheme();
    els.usernameInput.value = localStorage.getItem("gochat:username") || "";
    refreshIcons();
    loadRooms();
    setInterval(loadRooms, 5000);
})();