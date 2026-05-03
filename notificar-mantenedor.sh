#!/bin/bash
set -e

echo "🔒 Notificación Segura - DarkMax Bot"
echo "====================================="
echo ""

# Verificar que estamos en el directorio correcto
if [ ! -f "darkmax.go" ]; then
    echo "❌ Error: Ejecuta desde el directorio Bot/"
    exit 1
fi

# Verificar SSH
echo "🔑 Verificando conexión SSH a GitHub..."
if ssh -T git@github.com 2>&1 | grep -q "successfully authenticated"; then
    USERNAME=$(ssh -T git@github.com 2>&1 | sed -n 's/.*Hi \([^!]*\)!.*/\1/p')
    echo "✅ Conectado como: $USERNAME"
else
    echo "❌ No hay conexión SSH a GitHub"
    echo "   Configura SSH: https://docs.github.com/es/authentication/connecting-to-github-with-ssh"
    exit 1
fi

# Verificar gh
echo "📦 Verificando GitHub CLI..."
if command -v gh &> /dev/null; then
    GH_CMD="gh"
elif [ -f "$HOME/gh_2.88.1_linux_amd64/bin/gh" ]; then
    GH_CMD="$HOME/gh_2.88.1_linux_amd64/bin/gh"
    echo "   Usando gh en: $GH_CMD"
else
    echo "⚠️  GitHub CLI no encontrado"
    GH_CMD=""
fi

# Verificar autenticación gh
if [ -n "$GH_CMD" ]; then
    if $GH_CMD auth status &> /dev/null; then
        echo "✅ GitHub CLI autenticado"
        GH_AUTHED=true
    else
        echo "⚠️  GitHub CLI no autenticado"
        GH_AUTHED=false
    fi
fi

echo ""
echo "📄 Archivos preparados:"
echo "   • security-fixes.patch      (1085 líneas de cambios)"
echo "   • FOR_MAINTAINER.md         (Mensaje profesional para el mantenedor)"
echo "   • ISSUES_SUMMARY.md         (Issues listos para GitHub)"
echo "   • USER_INSTRUCTIONS.md      (Instrucciones detalladas)"
echo "   • SECURITY_ANALYSIS.md      (Análisis técnico completo)"
echo ""

# Mostrar opciones
echo "🎯 ELIGE UNA OPCIÓN:"
echo ""
echo "1) 📤 Crear Fork y Pull Request automático (requiere gh autenticado)"
echo "2) 📧 Crear Issue en el repositorio original"
echo "3) 🔧 Aplicar parches localmente y configurar"
echo "4) 📋 Solo mostrar instrucciones"
echo "5) 🚪 Salir"
echo ""

read -p "Opción [1-5]: " OPTION

case $OPTION in
    1)
        echo ""
        echo "🔄 Creando Fork y Pull Request..."
        echo ""
        
        if [ "$GH_AUTHED" = false ]; then
            echo "⚠️  Necesitas autenticar GitHub CLI primero:"
            echo ""
            echo "   $GH_CMD auth login --web"
            echo ""
            echo "O exporta un token:"
            echo "   export GH_TOKEN=ghp_tu_token"
            echo ""
            read -p "¿Quieres intentar autenticar ahora? (s/n): " AUTH_NOW
            if [[ $AUTH_NOW =~ ^[Ss]$ ]]; then
                $GH_CMD auth login --web
                if $GH_CMD auth status &> /dev/null; then
                    echo "✅ Autenticación exitosa"
                else
                    echo "❌ Autenticación fallida"
                    exit 1
                fi
            else
                echo "❌ No se puede continuar sin autenticación"
                exit 1
            fi
        fi
        
        # Crear fork
        echo "🍴 Creando fork en tu cuenta..."
        $GH_CMD repo fork MaxAndre01/Bot --clone=false --remote=true
        
        # Obtener URL del fork
        FORK_URL="git@github.com:$USERNAME/Bot.git"
        
        # Añadir remote si no existe
        if ! git remote | grep -q "myfork"; then
            git remote add myfork "$FORK_URL"
        fi
        
        # Pushear branch
        echo "📤 Subiendo cambios a tu fork..."
        git push myfork security-improvements
        
        # Crear PR
        echo "🔄 Creando Pull Request..."
        $GH_CMD pr create --base main --head "$USERNAME:security-improvements" \
            --title "[SECURITY] Mejoras de seguridad: credenciales a variables de entorno" \
            --body-file FOR_MAINTAINER.md
        
        echo ""
        echo "✅ Pull Request creado exitosamente!"
        echo "   El mantenedor ha sido notificado discretamente."
        ;;
    
    2)
        echo ""
        echo "📝 Creando Issue de seguridad..."
        echo ""
        
        if [ "$GH_AUTHED" = true ]; then
            echo "Usando GitHub CLI para crear issue..."
            $GH_CMD issue create --repo MaxAndre01/Bot \
                --title "[SECURITY] Mejoras de seguridad sugeridas" \
                --body-file FOR_MAINTAINER.md \
                --label "security,enhancement"
            
            echo "✅ Issue creado exitosamente!"
        else
            echo "📋 Copia el siguiente contenido y créalo manualmente:"
            echo ""
            echo "URL: https://github.com/MaxAndre01/Bot/issues/new"
            echo ""
            echo "Título: [SECURITY] Mejoras de seguridad sugeridas"
            echo "Etiquetas: security, enhancement"
            echo ""
            echo "Cuerpo:"
            cat FOR_MAINTAINER.md
        fi
        ;;
    
    3)
        echo ""
        echo "🔧 Aplicando parches localmente..."
        
        # Verificar si ya hay cambios
        if git status --porcelain | grep -q "darkmax.go"; then
            echo "⚠️  Ya hay cambios en darkmax.go. ¿Continuar? (s/n): "
            read CONFIRM
            if [[ ! $CONFIRM =~ ^[Ss]$ ]]; then
                exit 0
            fi
        fi
        
        # Aplicar patch
        echo "📋 Aplicando security-fixes.patch..."
        git apply security-fixes.patch
        
        echo ""
        echo "✅ Parches aplicados!"
        echo ""
        echo "📝 Siguientes pasos:"
        echo "   1. cp .env.example .env"
        echo "   2. Edita .env con tus credenciales REALES"
        echo "   3. go build -o darkmax"
        echo "   4. ./darkmax"
        echo ""
        echo "⚠️  IMPORTANTE: Revoca las credenciales expuestas!"
        echo "   - OpenRouter: https://openrouter.ai/keys"
        echo "   - Telegram: Genera nuevo token en @BotFather"
        ;;
    
    4)
        echo ""
        cat USER_INSTRUCTIONS.md
        ;;
    
    5)
        echo "👋 Saliendo..."
        exit 0
        ;;
    
    *)
        echo "❌ Opción inválida"
        exit 1
        ;;
esac

echo ""
echo "====================================="
echo "🎉 Proceso completado!"
echo "====================================="