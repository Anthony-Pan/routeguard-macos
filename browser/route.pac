function FindProxyForURL(url, host) {
  var zones = [
    "claude.ai",
    "claude.com",
    "anthropic.com",
    "claudeusercontent.com",
    "claudemcpcontent.com",
    "claude.site",
    "openai.com",
    "chatgpt.com",
    "oaistatic.com",
    "oaiusercontent.com",
    "chat.com",
    "oaistatsig.com",
    "cdn.openaimerge.com",
    "google.com",
    "google.com.hk",
    "google.cn",
    "g.cn",
    "google.com.tw",
    "google.co.jp",
    "google.co.uk",
    "google.com.sg",
    "googleapis.com",
    "googleusercontent.com",
    "gstatic.com",
    "gstatic.cn",
    "googleapis.cn",
    "googlevideo.com",
    "googlehosted.com",
    "g.co",
    "goo.gl",
    "gmail.com",
    "googlemail.com",
    "youtube.com",
    "youtube-nocookie.com",
    "youtu.be",
    "ytimg.com",
    "ggpht.com",
    "ai.google",
    "gemini.google"
  ];
  var name = host.toLowerCase().replace(/[.]+$/, "");
  for (var i = 0; i < zones.length; i++) {
    if (name === zones[i] || name.slice(-zones[i].length - 1) === "." + zones[i]) {
      return "PROXY 127.0.0.1:47871";
    }
  }
  return "DIRECT";
}
