package com.ailauncher;

import android.app.Activity;
import android.content.SharedPreferences;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * ailauncher 手机端 —— 纯原生 UI（无 WebView、无 HTML）。
 *
 * 深色主题自绘：顶部标题栏 + 横向导航（总览/版本/模组/服务器/日志/设置），
 * 内容为程序化构建的卡片列表。数据来自后台 Go 内核的本地 RPC
 * （POST http://127.0.0.1:28866，body {"m":"方法"}），与桌面端同一套业务代码。
 */
public class MainActivity extends Activity {
    private static final String PORT = "28866";
    private static final String BIN = "ailauncher";

    // 内置游戏内核（源码级集成的 PojavLauncher 后端）
    private static final String KPKG = "org.angelauramc.amethyst";
    private static final String KENTRY = "net.kdt.pojavlaunch.TestStorageActivity";
    private static final String KPREF = "net.kdt.pojavlaunch_preferences";
    private static final String KPROFILE = ".ailauncher";

    // 与桌面端自绘 UI 同一套配色
    private static final int C_BG = 0xFF14161C;
    private static final int C_PANEL = 0xFF1C2028;
    private static final int C_PANEL2 = 0xFF232833;
    private static final int C_BORDER = 0xFF2C3340;
    private static final int C_TEXT = 0xFFE8ECF2;
    private static final int C_DIM = 0xFF9AA4B2;
    private static final int C_GREEN = 0xFF50F0A0;
    private static final int C_BLUE = 0xFF3D8BFF;
    private static final int C_DARK = 0xFF10131A;

    private static final String[] NAVS = {"总览", "版本", "模组", "服务器", "日志", "设置"};

    private final Handler ui = new Handler(Looper.getMainLooper());
    private final ExecutorService pool = Executors.newFixedThreadPool(2);

    private LinearLayout content;
    private TextView[] navBtns;
    private int page = 0;
    private String state = "{}";
    private String[] verList = new String[0];
    private String[] modList = new String[0];
    private boolean verTried = false;   // 是否已请求过版本清单（防止空列表时无限重发 RPC）
    private String verErr = "";         // 版本清单获取失败原因
    private String[][] searchList = new String[0][];
    private String[] srvList = new String[0];
    private String logText = "";
    private String curVer = "";
    private boolean busy = false;
    private volatile boolean alive = false;
    private Process proc;
    private volatile String kernelState = "";

    @Override public void onCreate(Bundle b) {
        super.onCreate(b);
        try {
            getWindow().setStatusBarColor(C_BG);
            getWindow().setNavigationBarColor(C_BG);
        } catch (Throwable ignored) { }

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setBackgroundColor(C_BG);

        // ---- 顶栏 ----
        LinearLayout top = new LinearLayout(this);
        top.setOrientation(LinearLayout.HORIZONTAL);
        top.setGravity(Gravity.CENTER_VERTICAL);
        top.setPadding(dp(16), dp(12), dp(16), dp(12));
        TextView logo = new TextView(this);
        logo.setText("ailauncher");
        logo.setTextColor(C_GREEN);
        logo.setTextSize(18);
        logo.setTypeface(Typeface.DEFAULT_BOLD);
        top.addView(logo);
        TextView ver = new TextView(this);
        ver.setText(" v1.2");
        ver.setTextColor(C_DIM);
        ver.setTextSize(13);
        top.addView(ver);
        View sp = new View(this);
        top.addView(sp, new LinearLayout.LayoutParams(0, 1, 1));
        TextView guest = new TextView(this);
        guest.setText("本机");
        guest.setTextColor(C_DIM);
        guest.setTextSize(13);
        top.addView(guest);
        root.addView(top, new LinearLayout.LayoutParams(-1, -2));

        View l1 = new View(this);
        l1.setBackgroundColor(C_BORDER);
        root.addView(l1, new LinearLayout.LayoutParams(-1, dp(1)));

        // ---- 横向导航 ----
        HorizontalScrollView navScroll = new HorizontalScrollView(this);
        navScroll.setHorizontalScrollBarEnabled(false);
        navScroll.setBackgroundColor(C_PANEL);
        LinearLayout nav = new LinearLayout(this);
        nav.setOrientation(LinearLayout.HORIZONTAL);
        nav.setPadding(dp(6), dp(6), dp(6), dp(6));
        navBtns = new TextView[NAVS.length];
        for (int i = 0; i < NAVS.length; i++) {
            final int idx = i;
            TextView t = new TextView(this);
            t.setText(NAVS[i]);
            t.setTextSize(14);
            t.setPadding(dp(14), dp(8), dp(14), dp(8));
            t.setGravity(Gravity.CENTER);
            GradientDrawable bg = new GradientDrawable();
            bg.setColor(Color.TRANSPARENT);
            bg.setCornerRadius(dp(6));
            t.setBackground(bg);
            t.setOnClickListener(new View.OnClickListener() {
                public void onClick(View v) { switchPage(idx); }
            });
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(-2, -2);
            lp.setMargins(dp(3), 0, dp(3), 0);
            nav.addView(t, lp);
            navBtns[i] = t;
        }
        navScroll.addView(nav);
        root.addView(navScroll, new LinearLayout.LayoutParams(-1, -2));

        View l2 = new View(this);
        l2.setBackgroundColor(C_BORDER);
        root.addView(l2, new LinearLayout.LayoutParams(-1, dp(1)));

        // ---- 内容区 ----
        content = new LinearLayout(this);
        content.setOrientation(LinearLayout.VERTICAL);
        content.setPadding(dp(12), dp(12), dp(12), dp(24));
        ScrollView sc = new ScrollView(this);
        sc.setFillViewport(true);
        sc.addView(content, new ViewGroup.LayoutParams(-1, -2));
        root.addView(sc, new LinearLayout.LayoutParams(-1, -1, 1));

        setContentView(root);
        switchPage(0);
        probeKernel();

        if (Build.VERSION.SDK_INT <= 29) {
            try {
                requestPermissions(new String[]{
                        "android.permission.READ_EXTERNAL_STORAGE",
                        "android.permission.WRITE_EXTERNAL_STORAGE"}, 1);
            } catch (Throwable ignored) { }
        }
        Thread th = new Thread(new Runnable() {
            public void run() {
                try {
                    startKernel();
                    alive = true;
                    rpcBoot();
                } catch (Throwable e) {
                    final String m = String.valueOf(e);
                    ui.post(new Runnable() { public void run() { toast("内核启动失败：" + m); } });
                }
            }
        });
        th.setDaemon(true);
        th.start();
        pool.execute(refreshLoop);
    }

    // ---------- 导航 ----------

    private void switchPage(int p) {
        page = p;
        for (int i = 0; i < navBtns.length; i++) {
            GradientDrawable bg = new GradientDrawable();
            bg.setCornerRadius(dp(6));
            if (i == p) {
                navBtns[i].setTextColor(C_GREEN);
                navBtns[i].setTypeface(Typeface.DEFAULT_BOLD);
                bg.setColor(C_PANEL2);
            } else {
                navBtns[i].setTextColor(C_TEXT);
                navBtns[i].setTypeface(Typeface.DEFAULT);
                bg.setColor(Color.TRANSPARENT);
            }
            navBtns[i].setBackground(bg);
        }
        render();
    }

    // ---------- 页面渲染（主线程） ----------

    private void render() {
        if (content == null) return;
        content.removeAllViews();
        switch (page) {
            case 0: pageHome(); break;
            case 1: pageVersions(); break;
            case 2: pageMods(); break;
            case 3: pageServers(); break;
            case 4: pageLog(); break;
            default: pageSettings(); break;
        }
    }

    private void pageHome() {
        content.addView(title("总览 · 直连官方源 · 无中转"));
        content.addView(card("官方版本", numOr(state, "versions")));
        content.addView(spacer());
        content.addView(card("推荐服务器", numOr(state, "servers")));
        content.addView(spacer());
        String last = str(state, "last");
        content.addView(card("上次版本", last.isEmpty() ? "—" : last));
        content.addView(spacer());
        String mir = str(state, "mirror");
        content.addView(card("下载源", mir.isEmpty() ? "官方" : mir));

        content.addView(spacer());
        LinearLayout p = panel();
        p.addView(subTitle("快速开始"));
        if (!curVer.isEmpty()) p.addView(dimLine(curVer));
        LinearLayout row = new LinearLayout(this);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setPadding(0, dp(10), 0, 0);
        Button go = btn("下载并启动", C_BLUE, C_TEXT);
        go.setOnClickListener(new View.OnClickListener() {
            public void onClick(View v) { launch(curVer.isEmpty() ? "26.4-snapshot-6" : curVer); }
        });
        row.addView(go, new LinearLayout.LayoutParams(0, -2, 1));
        View g = new View(this);
        row.addView(g, new LinearLayout.LayoutParams(dp(8), 1));
        Button ref = btn("刷新版本", C_PANEL2, C_TEXT);
        ref.setOnClickListener(new View.OnClickListener() {
            public void onClick(View v) {
                rpc("Versions", "{}");
                toast("正在刷新版本列表…");
            }
        });
        row.addView(ref, new LinearLayout.LayoutParams(0, -2, 1));
        p.addView(row);
        content.addView(p);

        content.addView(spacer());
        content.addView(logPanel());
    }

    private void pageVersions() {
        content.addView(title("版本 · " + verList.length + " 个 · 点击直接启动"));
        if (verList.length == 0) {
            if (!verTried) {
                verTried = true;
                content.addView(dimLine("加载中…"));
                rpc("Versions", "{}");
            } else {
                content.addView(dimLine("版本清单获取失败" + (verErr.isEmpty() ? "" : "：" + verErr)));
                LinearLayout rp = panel();
                Button rt = btn("重试", C_BLUE, C_TEXT);
                rt.setOnClickListener(new View.OnClickListener() {
                    public void onClick(View v) {
                        verTried = false;
                        toast("重试中…");
                        rpc("Versions", "{}");
                        render();
                    }
                });
                rp.addView(rt);
                content.addView(rp);
                content.addView(dimLine("提示：若多次失败，请检查网络后到「设置」切换下载源"));
            }
            return;
        }
        int n = Math.min(verList.length, 150);
        for (int i = 0; i < n; i++) {
            final String id = idOf(verList[i]);
            String tp = verList[i].contains("|") ? verList[i].substring(verList[i].indexOf('|') + 1) : "";
            LinearLayout row = panel();
            row.setOrientation(LinearLayout.HORIZONTAL);
            row.setGravity(Gravity.CENTER_VERTICAL);
            TextView tv = new TextView(this);
            tv.setText(id);
            tv.setTextColor(C_TEXT);
            tv.setTextSize(14);
            tv.setSingleLine(true);
            tv.setLayoutParams(new LinearLayout.LayoutParams(0, -2, 1));
            row.addView(tv);
            if (tp.contains("snapshot")) row.addView(tag("快照", C_DIM));
            else if (tp.contains("rc") || tp.contains("pre")) row.addView(tag("预览", C_DIM));
            else row.addView(tag("正式", C_GREEN));
            View gv = new View(this);
            row.addView(gv, new LinearLayout.LayoutParams(dp(8), 1));
            Button bt = btn("启动", C_BLUE, C_TEXT);
            bt.setOnClickListener(new View.OnClickListener() {
                public void onClick(View v) { launch(id); }
            });
            row.addView(bt);
            content.addView(row);
            content.addView(spacer());
        }
    }

    private EditText modSearchBox;

    private void pageMods() {
        content.addView(title("模组 · 搜索 + 精选推荐，均可一键安装"));
        // v1.2 恢复搜索：与推荐共存
        LinearLayout srow = new LinearLayout(this);
        srow.setOrientation(LinearLayout.HORIZONTAL);
        srow.setGravity(Gravity.CENTER_VERTICAL);
        modSearchBox = new EditText(this);
        modSearchBox.setHint("搜索模组（Modrinth）");
        modSearchBox.setTextSize(13);
        modSearchBox.setTextColor(C_TEXT);
        modSearchBox.setSingleLine(true);
        LinearLayout.LayoutParams ep = new LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f);
        ep.setMargins(0, 0, dp(8), 0);
        modSearchBox.setLayoutParams(ep);
        srow.addView(modSearchBox);
        Button sb = btn("搜索", C_BLUE, C_DARK);
        sb.setOnClickListener(new View.OnClickListener() {
            public void onClick(View v) {
                String q = modSearchBox.getText().toString().trim();
                if (q.isEmpty()) { toast("先输入关键词"); return; }
                busy = true;
                toast("搜索中…");
                rpc("Search", obj("src", "modrinth", "q", q, "mc", curVer.isEmpty() ? "1.20.1" : curVer, "loader", "fabric"));
            }
        });
        srow.addView(sb);
        content.addView(srow);
        content.addView(spacer());
        if (searchList.length > 0) {
            content.addView(dimLine("搜索结果 · " + searchList.length + " 条"));
            for (final String[] f : searchList) {
                LinearLayout p = panel();
                TextView name = new TextView(this);
                name.setText(f[0]);
                name.setTextColor(C_TEXT);
                name.setTextSize(14);
                name.setTypeface(Typeface.DEFAULT_BOLD);
                p.addView(name);
                p.addView(dimLine(f[1]));
                LinearLayout row = new LinearLayout(this);
                row.setOrientation(LinearLayout.HORIZONTAL);
                row.setGravity(Gravity.END);
                row.setPadding(0, dp(8), 0, 0);
                Button bt = btn("一键安装", C_GREEN, C_DARK);
                bt.setOnClickListener(new View.OnClickListener() {
                    public void onClick(View v2) {
                        rpc("InstallMod", obj("src", f[2], "id", f[3], "mc", curVer.isEmpty() ? "1.20.1" : curVer, "loader", "fabric"));
                        toast("开始安装 " + f[0]);
                    }
                });
                row.addView(bt);
                p.addView(row);
                content.addView(p);
                content.addView(spacer());
            }
            content.addView(dimLine("―― 精选推荐 ――"));
        }
        if (modList.length == 0) {
            content.addView(dimLine("加载中…"));
            rpc("Mods", "{}");
            return;
        }
        for (String m : modList) {
            final String[] f = m.split("\\|", -1);
            if (f.length < 6) continue;
            LinearLayout p = panel();
            TextView name = new TextView(this);
            name.setText(f[0] + "   " + f[4] + " · " + f[5]);
            name.setTextColor(C_TEXT);
            name.setTextSize(14);
            name.setTypeface(Typeface.DEFAULT_BOLD);
            p.addView(name);
            p.addView(dimLine(f[1]));
            LinearLayout row = new LinearLayout(this);
            row.setOrientation(LinearLayout.HORIZONTAL);
            row.setGravity(Gravity.END);
            row.setPadding(0, dp(8), 0, 0);
            Button bt = btn("一键安装", C_GREEN, C_DARK);
            bt.setOnClickListener(new View.OnClickListener() {
                public void onClick(View v) {
                    rpc("ModInstall", obj("id", f[3], "src", f[2], "mc", f[4], "loader", f[5]));
                    toast("开始安装 " + f[0]);
                }
            });
            row.addView(bt);
            p.addView(row);
            content.addView(p);
            content.addView(spacer());
        }
    }

    private void pageServers() {
        content.addView(title("联机 · 推荐服务器 · 点击复制地址"));
        if (srvList.length == 0) {
            content.addView(dimLine("加载中…"));
            rpc("Servers", "{}");
            return;
        }
        for (String s : srvList) {
            final String[] f = s.split("\\|", -1);
            if (f.length < 5) continue;
            LinearLayout p = panel();
            p.setOrientation(LinearLayout.HORIZONTAL);
            p.setGravity(Gravity.CENTER_VERTICAL);
            LinearLayout col = new LinearLayout(this);
            col.setOrientation(LinearLayout.VERTICAL);
            col.setLayoutParams(new LinearLayout.LayoutParams(0, -2, 1));
            TextView name = new TextView(this);
            name.setText(f[0] + "   " + f[3]);
            name.setTextColor(C_TEXT);
            name.setTextSize(14);
            name.setTypeface(Typeface.DEFAULT_BOLD);
            col.addView(name);
            col.addView(dimLine(f[2].isEmpty() ? f[1] : f[2]));
            p.addView(col);
            TextView st = new TextView(this);
            st.setText(f[4].isEmpty() ? "在线" : f[4]);
            st.setTextColor(C_GREEN);
            st.setTextSize(12);
            p.addView(st);
            p.setOnClickListener(new View.OnClickListener() {
                public void onClick(View v) {
                    copy(f[1]);
                    toast("已复制 " + f[1]);
                }
            });
            content.addView(p);
            content.addView(spacer());
        }
        content.addView(spacer());
        LinearLayout p = panel();
        p.addView(subTitle("开设自己的服务器"));
        p.addView(dimLine("提交服务器信息后需要管理员审核，通过后才会出现在推荐列表里。"));
        Button bt = btn("提交服务器", C_PANEL2, C_TEXT);
        bt.setPadding(0, dp(10), 0, 0);
        bt.setOnClickListener(new View.OnClickListener() {
            public void onClick(View v) { toast("请在管理入口提交（需 admin 审核）"); }
        });
        p.addView(bt);
        content.addView(p);
    }

    private void pageLog() {
        content.addView(title("运行日志"));
        content.addView(logPanel());
    }

    private void pageSettings() {
        content.addView(title("设置"));
        String pl = str(state, "player");
        content.addView(kvCard("玩家", pl.isEmpty() ? "Steve" : pl));
        content.addView(spacer());
        content.addView(kvCard("数据目录", str(state, "home")));
        content.addView(spacer());
        String mir = str(state, "mirror");
        content.addView(kvCard("下载源", mir.isEmpty() ? "官方优先 + 镜像回退" : mir));
        content.addView(spacer());
        String mem = str(state, "mem");
        content.addView(kvCard("内存", mem.isEmpty() ? "2048MB" : mem + "MB"));

        content.addView(spacer());
        LinearLayout p = panel();
        p.addView(subTitle("游戏内核"));
        boolean inst = kernelInstalled();
        if (inst) {
            p.addView(kvCard("状态", "已内置 · " + kernelVersion()));
            p.addView(dimLine("内核来自 Amethyst / PojavLauncher 源码级集成，已随应用内置，无需另行下载。"));
            Button op = btn("打开内核启动页", C_PANEL2, C_TEXT);
            op.setPadding(0, dp(10), 0, dp(2));
            op.setOnClickListener(new View.OnClickListener() {
                public void onClick(View v) { openKernelUi(); }
            });
            p.addView(op);
        } else {
            p.addView(kvCard("状态", "待部署（随包内置）"));
            p.addView(dimLine("PojavLauncher 内核已打包在应用内（FCL 方式）。首次使用点一次「安装内置内核」，系统安装器确认后即可直接启动 Minecraft，无需自行寻找 PojavLauncher。"));
            Button bt = btn("安装内置内核", C_GREEN, C_DARK);
            bt.setPadding(0, dp(12), 0, dp(2));
            bt.setOnClickListener(new View.OnClickListener() {
                public void onClick(View v) { installKernel(); }
            });
            p.addView(bt);
        }
        content.addView(p);

        content.addView(spacer());
        LinearLayout about = panel();
        about.addView(subTitle("关于"));
        about.addView(dimLine("ailauncher v1.2 · 直连 Mojang / Modrinth / CurseForge 官方源，不经过任何中转服务器。"));
        content.addView(about);
    }

    // ---------- 控件工厂 ----------

    private TextView title(String s) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextColor(C_TEXT);
        t.setTextSize(16);
        t.setTypeface(Typeface.DEFAULT_BOLD);
        t.setPadding(0, dp(2), 0, dp(10));
        return t;
    }

    private TextView subTitle(String s) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextColor(C_TEXT);
        t.setTextSize(14);
        t.setTypeface(Typeface.DEFAULT_BOLD);
        return t;
    }

    private TextView dimLine(String s) {
        TextView t = new TextView(this);
        t.setText(s == null ? "" : s);
        t.setTextColor(C_DIM);
        t.setTextSize(12);
        t.setPadding(0, dp(4), 0, 0);
        return t;
    }

    private View spacer() {
        View v = new View(this);
        v.setLayoutParams(new LinearLayout.LayoutParams(1, dp(8)));
        return v;
    }

    private LinearLayout panel() {
        LinearLayout p = new LinearLayout(this);
        p.setOrientation(LinearLayout.VERTICAL);
        p.setPadding(dp(14), dp(12), dp(14), dp(12));
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(C_PANEL);
        bg.setCornerRadius(dp(10));
        bg.setStroke(dp(1), C_BORDER);
        p.setBackground(bg);
        return p;
    }

    private LinearLayout card(String k, String v) {
        LinearLayout p = panel();
        p.setOrientation(LinearLayout.HORIZONTAL);
        p.setGravity(Gravity.CENTER_VERTICAL);
        TextView a = new TextView(this);
        a.setText(v);
        a.setTextColor(C_GREEN);
        a.setTextSize(20);
        a.setTypeface(Typeface.DEFAULT_BOLD);
        a.setLayoutParams(new LinearLayout.LayoutParams(0, -2, 1));
        p.addView(a);
        TextView b = new TextView(this);
        b.setText(k);
        b.setTextColor(C_DIM);
        b.setTextSize(13);
        p.addView(b);
        return p;
    }

    private LinearLayout kvCard(String k, String v) {
        LinearLayout p = panel();
        p.setOrientation(LinearLayout.HORIZONTAL);
        TextView a = new TextView(this);
        a.setText(k);
        a.setTextColor(C_DIM);
        a.setTextSize(13);
        a.setLayoutParams(new LinearLayout.LayoutParams(0, -2, 1));
        p.addView(a);
        TextView b = new TextView(this);
        b.setText(v == null ? "" : v);
        b.setTextColor(C_TEXT);
        b.setTextSize(13);
        p.addView(b);
        return p;
    }

    private LinearLayout logPanel() {
        LinearLayout p = panel();
        p.addView(subTitle("运行日志"));
        TextView t = new TextView(this);
        t.setText(logText.isEmpty() ? "暂无日志" : logText);
        t.setTextColor(C_DIM);
        t.setTextSize(11);
        t.setTypeface(Typeface.MONOSPACE);
        t.setPadding(0, dp(8), 0, 0);
        p.addView(t);
        return p;
    }

    private TextView tag(String s, int col) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextColor(col);
        t.setTextSize(11);
        t.setPadding(dp(6), dp(2), dp(6), dp(2));
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(0x1FFFFFFF);
        bg.setCornerRadius(dp(4));
        t.setBackground(bg);
        return t;
    }

    private Button btn(String label, int bgCol, int fgCol) {
        Button b = new Button(this);
        b.setText(label);
        b.setAllCaps(false);
        b.setTextSize(13);
        b.setTextColor(fgCol);
        b.setPadding(dp(14), dp(8), dp(14), dp(8));
        b.setMinHeight(0);
        b.setMinimumHeight(0);
        b.setMinWidth(0);
        b.setMinimumWidth(0);
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(bgCol);
        bg.setCornerRadius(dp(8));
        b.setBackground(bg);
        return b;
    }

    private int dp(int v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }

    // ---------- Go 内核与 RPC ----------

    private void startKernel() throws Exception {
        File bin = new File(getFilesDir(), BIN);
        File mark = new File(getFilesDir(), ".ver");
        String want = String.valueOf(getPackageManager().getPackageInfo(getPackageName(), 0).versionCode);
        boolean fresh = !bin.exists() || bin.length() == 0;
        if (!fresh && mark.exists()) {
            byte[] mb = new byte[(int) mark.length()];
            InputStream mi = new java.io.FileInputStream(mark);
            mi.read(mb);
            mi.close();
            fresh = !want.equals(new String(mb).trim());
        }
        if (fresh) {
            InputStream in = getAssets().open(BIN);
            FileOutputStream out = new FileOutputStream(bin);
            byte[] buf = new byte[1 << 16];
            int n;
            while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
            in.close();
            out.close();
            bin.setExecutable(true, false);
            FileOutputStream mo = new FileOutputStream(mark);
            mo.write(want.getBytes());
            mo.close();
        }
        if (httpAlive()) return;

        ProcessBuilder pb = new ProcessBuilder(bin.getAbsolutePath());
        pb.environment().put("AIL_PORT", PORT);
        pb.environment().put("HOME", getFilesDir().getAbsolutePath());
        pb.environment().put("AIL_ANDROID", "1");
        pb.environment().put("TMPDIR", getCacheDir().getAbsolutePath());
        pb.redirectErrorStream(true);
        proc = pb.start();
        // 吞掉子进程输出，避免管道写满阻塞
        final InputStream out = proc.getInputStream();
        Thread drain = new Thread(new Runnable() {
            public void run() {
                byte[] buf = new byte[4096];
                try { while (out.read(buf) > 0) { } } catch (Throwable ignored) { }
            }
        });
        drain.setDaemon(true);
        drain.start();

        for (int i = 0; i < 60 && !httpAlive(); i++) Thread.sleep(250);
    }

    private boolean httpAlive() {
        try {
            java.net.Socket s = new java.net.Socket("127.0.0.1", Integer.parseInt(PORT));
            s.close();
            return true;
        } catch (Throwable e) {
            return false;
        }
    }

    private void rpc(final String m, final String body) {
        pool.execute(new Runnable() {
            public void run() {
                String r;
                try {
                    r = http(m, body);
                } catch (Throwable e) {
                    // v1.2 build7：异常不再吞掉，页面必须能看到失败原因
                    String msg = e.getMessage();
                    if (msg == null || msg.isEmpty()) msg = e.toString();
                    if (msg.length() > 160) msg = msg.substring(0, 160) + "…";
                    r = "{\"err\":\"请求失败：" + msg.replace("\"", "'") + "\"}";
                }
                apply(m, r);
            }
        });
    }

    private String http(String m, String body) throws Exception {
        // v1.1 bug 修复：请求体必须携带方法名 {"m":"...","a":...}，
        // 之前只发了参数体，服务端拿到的 m 是空串，所有请求都返回「未知方法」
        String wire = "{\"m\":\"" + m + "\",\"a\":" + body + "}";
        byte[] data = wire.getBytes(StandardCharsets.UTF_8);
        HttpURLConnection c = (HttpURLConnection) new URL("http://127.0.0.1:" + PORT + "/").openConnection();
        c.setRequestMethod("POST");
        c.setConnectTimeout(5000);
        c.setReadTimeout(120000);
        c.setDoOutput(true);
        c.setFixedLengthStreamingMode(data.length);
        c.setRequestProperty("Content-Type", "application/json");
        OutputStream os = c.getOutputStream();
        os.write(data);
        os.close();
        int code = c.getResponseCode();
        InputStream in = code < 400 ? c.getInputStream() : c.getErrorStream();
        ByteArrayOutputStream bo = new ByteArrayOutputStream();
        byte[] buf = new byte[8192];
        int n;
        while (in != null && (n = in.read(buf)) > 0) bo.write(buf, 0, n);
        if (in != null) in.close();
        return bo.toString("UTF-8");
    }

    private void rpcBoot() {
        rpc("State", "{}");
        rpc("Versions", "{}");
        rpc("Mods", "{}");
        rpc("Servers", "{}");
        rpc("Log", "{}");
    }

    private void apply(String m, String r) {
        if (r == null) r = "";
        if (m.equals("State")) {
            state = r.trim();
        } else if (m.equals("Versions")) {
            verList = splitList(field(r, "list"));
            String rec = field(r, "rec");
            if (!rec.isEmpty()) curVer = rec;
            verErr = verList.length == 0 ? field(r, "err") : "";
            verTried = true;
        } else if (m.equals("Mods")) {
            modList = splitList(r);
        } else if (m.equals("Search")) {
            busy = false;
            searchList = parseModResults(field(r, "list"));
            if (searchList.length == 0) toast("没有找到相关模组");
        } else if (m.equals("Servers")) {
            srvList = splitList(r);
        } else if (m.equals("Log")) {
            logText = unq(r);
        }
        ui.post(new Runnable() {
            public void run() { if (page >= 0) render(); }
        });
    }

    private final Runnable refreshLoop = new Runnable() {
        public void run() {
            while (true) {
                try {
                    Thread.sleep(4000);
                } catch (InterruptedException ignored) { }
                if (!alive) continue;
                try {
                    final String s = unq(http("Log", "{}"));
                    if (!s.equals(logText)) {
                        logText = s;
                        ui.post(new Runnable() {
                            public void run() { if (page == 0 || page == 4) render(); }
                        });
                    }
                } catch (Throwable ignored) { }
            }
        }
    };

    private void launch(final String ver) {
        if (busy) { toast("正在处理，请稍候"); return; }
        busy = true;
        toast("准备启动 " + ver);
        rpc("Launch", obj("ver", ver));
        ui.postDelayed(new Runnable() { public void run() { busy = false; } }, 4000);
    }

    // ---------- 内置游戏内核 ----------

    /** 探测内核是否已安装；安装变化时回调重绘（从系统安装器返回后自动刷新） */
    private void probeKernel() {
        String now = kernelInstalled() ? "installed" : "missing";
        if (!now.equals(kernelState)) {
            kernelState = now;
            if (page == 5) render();
        }
    }

    private boolean kernelInstalled() {
        try {
            getPackageManager().getPackageInfo(KPKG, 0);
            return true;
        } catch (Throwable e) {
            return false;
        }
    }

    private String kernelVersion() {
        try {
            PackageInfo pi = getPackageManager().getPackageInfo(KPKG, 0);
            return pi.versionName == null ? "已安装" : pi.versionName;
        } catch (Throwable e) {
            return "";
        }
    }

    /**
     * 首次使用：从内置资产解出内核 APK 并直接拉起系统安装器。
     * FCL 同款做法——用户不需要自己去应用商店或 GitHub 找 PojavLauncher。
     */
    private void installKernel() {
        if (kernelInstalled()) {
            toast("游戏内核已安装：" + kernelVersion());
            return;
        }
        if (busy) { toast("正在处理，请稍候"); return; }
        busy = true;
        toast("正在准备游戏内核…");
        new Thread(new Runnable() {
            public void run() {
                try {
                    File apk = new File(getCacheDir(), "ailauncher-kernel.apk");
                    if (!apk.exists() || apk.length() < 1 << 20) {
                        InputStream in = getAssets().open("kernel.apk");
                        FileOutputStream out = new FileOutputStream(apk);
                        byte[] buf = new byte[1 << 16];
                        int n;
                        while ((n = in.read(buf)) > 0) out.write(buf, 0, n);
                        in.close();
                        out.close();
                    }
                    apk.setReadable(true, false);
                    final android.content.Intent it = new android.content.Intent(android.content.Intent.ACTION_VIEW);
                    it.setDataAndType(android.net.Uri.fromFile(apk), "application/vnd.android.package-archive");
                    it.addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK
                            | android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION);
                    ui.post(new Runnable() {
                        public void run() {
                            try {
                                startActivity(it);
                                toast("请点「安装」完成内核部署（仅此一次）");
                            } catch (Throwable e) {
                                toast("无法拉起安装器：" + e);
                            }
                            busy = false;
                        }
                    });
                } catch (final Throwable e) {
                    ui.post(new Runnable() {
                        public void run() {
                            toast("内核释放失败：" + e);
                            busy = false;
                        }
                    });
                }
            }
        }).start();
    }

    /** 直接进入游戏内核的启动页（内置启动器，用户不接触原版 Pojav 界面） */
    private boolean openKernelUi() {
        android.content.Intent it = new android.content.Intent(android.content.Intent.ACTION_MAIN);
        it.setClassName(KPKG, KENTRY);
        it.addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK);
        try {
            startActivity(it);
            return true;
        } catch (Throwable e) {
            toast("内核启动页打不开：" + e);
            return false;
        }
    }

    /** 版本列表加载后把用户选中的版本写进内核的 launcher_profiles.json */
    private void syncKernelProfile(String ver) {
        if (!kernelInstalled() || ver == null || ver.isEmpty()) return;
        try {
            File home = android.os.Environment.getExternalStorageDirectory();
            File dir = new File(home, "games/PojavLauncher");
            if (!dir.exists()) dir = new File(home, "games/.minecraft");
            if (!dir.exists()) dir.mkdirs();
            File f = new File(dir, "launcher_profiles.json");
            String json = "{\n  \"profiles\": {\n    \"" + KPROFILE + "\": {\n      \"name\": \"ailauncher\",\n"
                    + "      \"lastVersionId\": \"" + ver + "\"\n    }\n  },\n"
                    + "  \"selectedProfile\": \"" + KPROFILE + "\"\n}\n";
            FileOutputStream o = new FileOutputStream(f);
            o.write(json.getBytes(StandardCharsets.UTF_8));
            o.close();
            // 同时把内核默认选中的 profile 指过去，省掉一次手动切换
            SharedPreferences sp = getSharedPreferences(KPREF, MODE_PRIVATE);
            sp.edit().putString("currentProfile", KPROFILE).apply();
        } catch (Throwable ignored) { }
    }

    /** 安卓端「启动游戏」入口 */
    private void launchGame(String ver) {
        syncKernelProfile(ver);
        toast("进入游戏内核，正在启动 Minecraft " + ver);
        openKernelUi();
    }

    // ---------- 工具 ----------

    private static String idOf(String p) {
        int i = p.indexOf('|');
        return i > 0 ? p.substring(0, i) : p;
    }

    /** 解析顶层字符串数组：[ "a","b" ] -> ["a","b"] */
    /** 解析 Search 返回的 list:[{src,id,name,desc,...}]，取 name|desc|src|id 四元组 */
    private static String[][] parseModResults(String json) {
        if (json == null || json.isEmpty()) return new String[0][];
        String[] objs = splitList(json); // 按 {} 切块（splitList 对对象数组同样适用）
        ArrayList<String[]> out = new ArrayList<String[]>();
        for (String o : objs) {
            String name = unq(field(o, "name"));
            String desc = unq(field(o, "desc"));
            String src = field(o, "src");
            String id = field(o, "id");
            if (name.isEmpty() || id.isEmpty()) continue;
            if (desc.length() > 60) desc = desc.substring(0, 60) + "…";
            out.add(new String[]{name, desc, src, id});
        }
        return out.toArray(new String[0][]);
    }

    private static String[] splitList(String json) {
        if (json == null) return new String[0];
        String s = json.trim();
        int lb = s.indexOf('[');
        int rb = s.lastIndexOf(']');
        if (lb < 0 || rb <= lb) return new String[0];
        s = s.substring(lb + 1, rb);
        if (s.trim().isEmpty()) return new String[0];
        ArrayList<String> out = new ArrayList<String>();
        int depth = 0;
        boolean inStr = false;
        StringBuilder cur = new StringBuilder();
        for (int i = 0; i < s.length(); i++) {
            char ch = s.charAt(i);
            if (inStr) {
                if (ch == '\\' && i + 1 < s.length()) { cur.append(s.charAt(++i)); continue; }
                if (ch == '"') { inStr = false; continue; }
                cur.append(ch);
                continue;
            }
            if (ch == '"') { inStr = true; continue; }
            if (ch == '{' || ch == '[') depth++;
            if (ch == '}' || ch == ']') depth--;
            if (ch == ',' && depth == 0) { out.add(cur.toString()); cur.setLength(0); continue; }
            if (ch == '{' || ch == '}') { cur.append(ch); continue; }
            cur.append(ch);
        }
        if (cur.length() > 0) out.add(cur.toString());
        return out.toArray(new String[0]);
    }

    private static String field(String json, String key) {
        if (json == null) return "";
        String pat = "\"" + key + "\"";
        int i = json.indexOf(pat);
        if (i < 0) return "";
        i = json.indexOf(':', i + pat.length());
        if (i < 0) return "";
        i++;
        while (i < json.length() && json.charAt(i) == ' ') i++;
        if (i < json.length() && json.charAt(i) == '"') {
            StringBuilder sb = new StringBuilder();
            i++;
            while (i < json.length() && json.charAt(i) != '"') {
                if (json.charAt(i) == '\\' && i + 1 < json.length()) i++;
                sb.append(json.charAt(i));
                i++;
            }
            return sb.toString();
        }
        int j = i;
        while (j < json.length() && ",}] \n".indexOf(json.charAt(j)) < 0) j++;
        return json.substring(i, j);
    }

    private static String unq(String s) {
        if (s == null) return "";
        s = s.trim();
        if (s.length() >= 2 && s.charAt(0) == '"' && s.charAt(s.length() - 1) == '"') {
            s = s.substring(1, s.length() - 1);
        }
        StringBuilder sb = new StringBuilder(s.length());
        for (int i = 0; i < s.length(); i++) {
            char ch = s.charAt(i);
            if (ch == '\\' && i + 1 < s.length()) {
                char n = s.charAt(++i);
                if (n == 'n') sb.append('\n');
                else if (n == 't') sb.append('\t');
                else sb.append(n);
            } else sb.append(ch);
        }
        return sb.toString();
    }

    private static String numOr(String json, String k) {
        String v = field(json, k);
        return v.isEmpty() ? "—" : v;
    }

    private static String str(String json, String k) { return field(json, k); }

    private static String obj(String... kv) {
        StringBuilder sb = new StringBuilder("{");
        for (int i = 0; i + 1 < kv.length; i += 2) {
            if (i > 0) sb.append(',');
            sb.append('"').append(kv[i]).append("\":\"").append(kv[i + 1] == null ? "" : kv[i + 1]).append('"');
        }
        return sb.append('}').toString();
    }

    private void toast(String s) {
        Toast.makeText(this, s, Toast.LENGTH_SHORT).show();
    }

    private void copy(String s) {
        try {
            android.content.ClipboardManager cm =
                    (android.content.ClipboardManager) getSystemService(CLIPBOARD_SERVICE);
            cm.setPrimaryClip(android.content.ClipData.newPlainText("server", s));
        } catch (Throwable ignored) { }
    }

    @Override protected void onResume() {
        super.onResume();
        probeKernel();
        if (alive) rpcBoot();
    }

    @Override protected void onDestroy() {
        page = -1;
        if (proc != null) proc.destroy();
        super.onDestroy();
    }
}
