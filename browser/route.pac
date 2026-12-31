function FindProxyForURL(url, host) {
  var zones = [
    "ai.google",
    "anthropic.com",
    "cdn.openaimerge.com",
    "chat.com",
    "chatgpt.com",
    "claude.ai",
    "claude.com",
    "claude.site",
    "claudemcpcontent.com",
    "claudeusercontent.com",
    "g.cn",
    "g.co",
    "gemini.google",
    "ggpht.com",
    "gmail.com",
    "goo.gl",
    "google.cn",
    "google.co.jp",
    "google.co.uk",
    "google.com",
    "google.com.hk",
    "google.com.sg",
    "google.com.tw",
    "googleapis.cn",
    "googleapis.com",
    "googlehosted.com",
    "googlemail.com",
    "googleusercontent.com",
    "googlevideo.com",
    "gstatic.cn",
    "gstatic.com",
    "oaistatic.com",
    "oaistatsig.com",
    "oaiusercontent.com",
    "openai.com",
    "youtu.be",
    "youtube-nocookie.com",
    "youtube.com",
    "ytimg.com"
  ];
  var name = host.toLowerCase().replace(/[.]+$/, "");
  for (var i = 0; i < zones.length; i++) {
    if (name === zones[i] || name.slice(-zones[i].length - 1) === "." + zones[i]) {
      return "PROXY 127.0.0.1:47871";
    }
  }
  return "DIRECT";
}
